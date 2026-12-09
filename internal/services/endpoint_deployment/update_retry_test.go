package endpoint_deployment

import (
	"errors"
	"testing"
	"time"

	"github.com/togethercomputer/together-go"
)

func TestDeploymentTransientForScale(t *testing.T) {
	t.Parallel()
	cases := []struct {
		state together.DeploymentStatusState
		want  bool
	}{
		{together.DeploymentStatusStateDeploymentStateStopping, true},
		{together.DeploymentStatusStateDeploymentStateProvisioning, true},
		{together.DeploymentStatusStateDeploymentStateReady, false},
		{together.DeploymentStatusStateDeploymentStateStopped, false},
		{together.DeploymentStatusStateDeploymentStateFailed, false},
		{together.DeploymentStatusStateDeploymentStateScaling, false},
	}
	for _, tc := range cases {
		dep := &together.EndpointDeployment{
			Status: together.DeploymentStatus{State: tc.state},
		}
		if got := deploymentTransientForScale(dep); got != tc.want {
			t.Fatalf("state=%s got=%v want=%v", tc.state, got, tc.want)
		}
	}
	if deploymentTransientForScale(nil) {
		t.Fatal("nil should not be transient")
	}
}

func TestScaleInProgressError(t *testing.T) {
	t.Parallel()
	if !scaleInProgressError(errors.New("teardown in progress (UserStopped)")) {
		t.Fatal("expected teardown match")
	}
	if !scaleInProgressError(errors.New("deployment is stopping")) {
		t.Fatal("expected stopping match")
	}
	if scaleInProgressError(errors.New("validation failed")) {
		t.Fatal("expected no match")
	}
}

func TestDeploymentPatchBackoff(t *testing.T) {
	t.Parallel()
	if d := deploymentPatchBackoff(1); d <= 0 {
		t.Fatalf("backoff(1)=%s", d)
	}
	if d := deploymentPatchBackoff(100); d != 5*time.Second {
		t.Fatalf("backoff(100)=%s want 5s", d)
	}
}

func TestParamsHasAutoscaling(t *testing.T) {
	t.Parallel()
	p := together.EndpointDeploymentUpdateParams{
		UpdateMask: together.String("inactiveTimeout,autoscaling"),
	}
	if !paramsHasAutoscaling(p) {
		t.Fatal("expected autoscaling in mask")
	}
	p.UpdateMask = together.String("inactiveTimeout")
	if paramsHasAutoscaling(p) {
		t.Fatal("did not expect autoscaling")
	}
}

func TestParamsIsScaleToZero(t *testing.T) {
	t.Parallel()
	zero := together.EndpointDeploymentUpdateParams{
		UpdateMask: together.String("autoscaling"),
		Autoscaling: together.DeploymentAutoscalingParam{
			MinReplicas: together.Int(0),
			MaxReplicas: together.Int(0),
		},
	}
	if !paramsIsScaleToZero(zero) {
		t.Fatal("expected 0/0 to be scale-to-zero")
	}

	scaleUp := together.EndpointDeploymentUpdateParams{
		UpdateMask: together.String("autoscaling"),
		Autoscaling: together.DeploymentAutoscalingParam{
			MinReplicas: together.Int(1),
			MaxReplicas: together.Int(2),
		},
	}
	if paramsIsScaleToZero(scaleUp) {
		t.Fatal("did not expect scale-up to be scale-to-zero")
	}

	minOnly := together.EndpointDeploymentUpdateParams{
		UpdateMask: together.String("autoscaling"),
		Autoscaling: together.DeploymentAutoscalingParam{
			MinReplicas: together.Int(0),
		},
	}
	if paramsIsScaleToZero(minOnly) {
		t.Fatal("omitted maxReplicas must not count as scale-to-zero")
	}

	empty := together.EndpointDeploymentUpdateParams{
		UpdateMask: together.String("autoscaling"),
	}
	if paramsIsScaleToZero(empty) {
		t.Fatal("empty autoscaling must not count as scale-to-zero")
	}
}
