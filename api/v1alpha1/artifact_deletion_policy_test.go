package v1alpha1

import (
	"strings"
	"testing"
)

func TestArtifactDeletionPolicyDefaultsToRetain(t *testing.T) {
	img := validControllerEvidenceImage()
	if got := img.ArtifactDeletionPolicy(); got != ArtifactDeletionPolicyRetain {
		t.Fatalf("policy = %q, want Retain", got)
	}
	if img.DeletesPublishedArtifacts() {
		t.Fatal("default must keep published artifacts")
	}
}

func TestArtifactDeletionPolicyDelete(t *testing.T) {
	img := validControllerEvidenceImage()
	img.Annotations = map[string]string{ArtifactDeletionPolicyAnnotation: " Delete "}
	if got := img.ArtifactDeletionPolicy(); got != ArtifactDeletionPolicyDelete {
		t.Fatalf("policy = %q, want Delete", got)
	}
	if !img.DeletesPublishedArtifacts() {
		t.Fatal("Delete must delete published artifacts")
	}
	if _, err := img.ValidateCreate(); err != nil {
		t.Fatalf("Delete must be accepted: %v", err)
	}
}

func TestArtifactDeletionPolicyRejectsUnknownValue(t *testing.T) {
	img := validControllerEvidenceImage()
	img.Annotations = map[string]string{ArtifactDeletionPolicyAnnotation: "delete"}
	_, err := img.ValidateCreate()
	if err == nil || !strings.Contains(err.Error(), ArtifactDeletionPolicyAnnotation) {
		t.Fatalf("err = %v, want rejection of the lowercase value", err)
	}
	if img.DeletesPublishedArtifacts() {
		t.Fatal("an invalid value must never delete")
	}
}

func TestArtifactDeletionPolicyChangeNeedsNoRebuild(t *testing.T) {
	old := validControllerEvidenceImage()
	old.Status.Phase = PhaseReady
	old.Annotations = map[string]string{ArtifactDeletionPolicyAnnotation: ArtifactDeletionPolicyDelete}
	updated := old.DeepCopy()
	updated.Annotations[ArtifactDeletionPolicyAnnotation] = ArtifactDeletionPolicyRetain
	if _, err := updated.ValidateUpdate(old); err != nil {
		t.Fatalf("promotion switches the policy without a rebuild: %v", err)
	}
}
