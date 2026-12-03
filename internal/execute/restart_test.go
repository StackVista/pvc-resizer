package execute_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/stackvista/pvc-resizer/internal/clock"
	"github.com/stackvista/pvc-resizer/internal/events"
	"github.com/stackvista/pvc-resizer/internal/execute"
	. "github.com/stackvista/pvc-resizer/internal/testutil"
)

func TestRestartWaitsForReadyReplicas(t *testing.T) {
	sts := STS("kafka", "data", "50Gi", "gp3")
	sts.Spec.Replicas = Ptr(int32(2))
	sts.Status.ReadyReplicas = 1
	pod := Pod("kafka", 0, "data")
	pod.OwnerReferences = []metav1.OwnerReference{{Kind: "StatefulSet", Name: "kafka"}}
	c := fake.NewSimpleClientset(sts, pod, PVC("data", "kafka", 0, "50Gi"))
	sim := NewSim(c, clock.NewFake(time.Now()))
	sim.OnPVCGet = nil
	deleted := func() bool {
		for _, a := range c.Actions() {
			if a.GetVerb() == "delete" && a.GetResource().Resource == "pods" {
				return true
			}
		}
		return false
	}
	k := &execute.K8s{Client: c, Clock: clock.NewFake(time.Now()), Poll: time.Millisecond,
		Recorder: &events.Fake{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan error, 1)
	go func() { done <- k.RestartPod(context.Background(), pod) }()
	time.Sleep(50 * time.Millisecond)
	if deleted() {
		t.Fatal("pod deleted while a replica was not ready")
	}
	s, _ := c.AppsV1().StatefulSets(NS).Get(context.Background(), "kafka", metav1.GetOptions{})
	s.Status.ReadyReplicas = 2
	if _, err := c.AppsV1().StatefulSets(NS).UpdateStatus(context.Background(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restart did not proceed")
	}
	if !deleted() {
		t.Error("pod not deleted")
	}
}
