package execute

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

type Outcome string

const (
	Done         Outcome = "Done"
	NeedsRestart Outcome = "NeedsRestart"
	Unattached   Outcome = "Unattached"
	NeedsOffline Outcome = "NeedsOffline"
)

type Executor interface {
	Expand(ctx context.Context, pvc *corev1.PersistentVolumeClaim, size resource.Quantity) error
	AwaitResize(ctx context.Context, pvc *corev1.PersistentVolumeClaim, size resource.Quantity) (Outcome, error)
	RestartPod(ctx context.Context, pod *corev1.Pod) error
	OrphanDelete(ctx context.Context, sts *appsv1.StatefulSet) error
	DeletePods(ctx context.Context, pvcs []*corev1.PersistentVolumeClaim) error
	AwaitControllerResize(ctx context.Context, pvc *corev1.PersistentVolumeClaim, size resource.Quantity) error
}
