package cell

import (
	"strings"
	"testing"
)

func TestTaskOutcomeOptIn(t *testing.T) {
	base := Spec{Image: "test", Name: "sdk-task:" + strings.Repeat("a", 64), TaskOutcome: true}
	base.Defaults()
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Spec){
		func(s *Spec) { s.Name = "sdk-task:secret" },
		func(s *Spec) { s.Mode = "agent"; s.Command = []string{"test"} },
		func(s *Spec) { s.Allow = []Endpoint{{Host: "example.com", Port: 443}} },
	} {
		s := base
		change(&s)
		if err := s.Validate(); err == nil {
			t.Fatalf("accepted invalid outcome session: %+v", s)
		}
	}
	for _, stage := range []string{"completed", "output", "artifact", "inference_audit", "execution", "canceled", "timeout", "cleanup"} {
		r := TaskOutcomeRequest{Stage: stage, ExecutionID: "exec"}
		if !r.Valid() {
			t.Fatal(stage)
		}
	}
	for _, stage := range []string{"completed", "output", "artifact", "inference_audit", "prepare", "unexpected"} {
		r := TaskOutcomeRequest{Stage: stage}
		if r.Valid() {
			t.Fatal(stage)
		}
	}
	for _, code := range []string{"prepare_failed", "start_failed", "prepare_canceled", "prepare_cleanup_failed", "inference_unavailable", "capacity", "audit_unavailable"} {
		if CreationMessage(code) == "" {
			t.Fatal(code)
		}
	}
	if CreationMessage("private") != "" {
		t.Fatal("unexpected code forwarded")
	}
}
