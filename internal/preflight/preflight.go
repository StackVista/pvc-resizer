package preflight

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"

	"github.com/stackvista/pvc-resizer/internal/execute"
	"github.com/stackvista/pvc-resizer/internal/live"
	"github.com/stackvista/pvc-resizer/internal/plan"
	"github.com/stackvista/pvc-resizer/internal/storageclass"
	"github.com/stackvista/pvc-resizer/internal/target"
)

const (
	ReasonNotBound      = "PVCNotBound"
	ReasonInfeasible    = "VolumeResizeInfeasible"
	ReasonNotExpandable = "StorageClassNotExpandable"
)

func Check(ctx context.Context, p plan.Plan, ts []target.Target, ls live.State, sc storageclass.Checker) ([]plan.Finding, error) {
	failures := append([]plan.Finding(nil), p.Failures...)
	scByVCT := map[string]*string{}
	for _, t := range ts {
		for _, v := range t.VCTs {
			scByVCT[t.StatefulSet+"/"+v.Name] = v.StorageClassName
		}
	}
	checked := map[string]storageclass.Verdict{}
	for _, it := range p.Items {
		for _, e := range it.Expand {
			pvc := ls.PVCs[e.Name]
			if pvc == nil {
				continue
			}
			if pvc.Status.Phase != corev1.ClaimBound {
				failures = append(failures, plan.Finding{
					Kind: "PersistentVolumeClaim", Name: e.Name, Reason: ReasonNotBound,
					Message: fmt.Sprintf("PVC is %q, expected Bound", pvc.Status.Phase),
				})
				continue
			}
			if stage, ok := execute.InfeasibleStage(pvc); ok {
				failures = append(failures, plan.Finding{
					Kind: "PersistentVolumeClaim", Name: e.Name, Reason: ReasonInfeasible,
					Message: infeasibleMessage(pvc, stage),
				})
			}
			name := scName(pvc, scByVCT[it.StatefulSet+"/"+e.VCT])
			if name == "" || sc == nil {
				continue
			}
			v, ok := checked[name]
			if !ok {
				var err error
				if v, err = sc.Expandable(ctx, name); err != nil {
					return nil, fmt.Errorf("check storage class %q: %w", name, err)
				}
				checked[name] = v
			}
			if v == storageclass.No {
				failures = append(failures, plan.Finding{
					Kind: "PersistentVolumeClaim", Name: e.Name, Reason: ReasonNotExpandable,
					Message: fmt.Sprintf("storage class %q does not allow volume expansion or does not exist", name),
				})
			}
		}
	}
	return failures, nil
}

func scName(pvc *corev1.PersistentVolumeClaim, fromTarget *string) string {
	if pvc.Spec.StorageClassName != nil {
		return *pvc.Spec.StorageClassName
	}
	if fromTarget != nil {
		return *fromTarget
	}
	return ""
}

func infeasibleMessage(pvc *corev1.PersistentVolumeClaim, stage string) string {
	msg := execute.ResizeErrorMessage(pvc)
	if msg == "" {
		msg = string(pvc.Status.AllocatedResourceStatuses[corev1.ResourceStorage])
	}
	return (&execute.ErrResizeInfeasible{PVC: pvc.Name, Stage: stage, Message: msg}).Error()
}
