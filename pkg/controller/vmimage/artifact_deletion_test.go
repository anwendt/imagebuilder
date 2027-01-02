package vmimage_test

import (
	"context"
	"log/slog"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/controller/vmimage"
	"github.com/anwendt/imagebuilder/pkg/plugin"
)

// ADR-012: only the deletion of a VMImage with artifact-deletion-policy Delete
// asks the provider to delete the published image.
func TestReconcile_Delete_PassesArtifactDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		name        string
		annotations map[string]string
		want        bool
	}{
		{name: "default retains", want: false},
		{name: "retain", annotations: map[string]string{v1alpha1.ArtifactDeletionPolicyAnnotation: "Retain"}, want: false},
		{name: "delete", annotations: map[string]string{v1alpha1.ArtifactDeletionPolicyAnnotation: "Delete"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provCfg := &v1alpha1.ProviderConfig{
				ObjectMeta: metav1.ObjectMeta{Name: "vs-cfg", Namespace: "default"},
				Spec:       v1alpha1.ProviderConfigSpec{Provider: "vsphere"},
			}
			now := metav1.Now()
			remoteRef := "vsphere://remote-build/build-1?imageRef=item-1"
			img := newImg("delete-policy", "default", v1alpha1.PhaseReady)
			img.Annotations = tc.annotations
			img.Finalizers = []string{"imagebuilder.io/cleanup"}
			img.DeletionTimestamp = &now
			img.Spec.Build.Mode = v1alpha1.BuildModeRemote
			img.Spec.Targets = []v1alpha1.TargetSpec{{ProviderConfigRef: v1alpha1.ProviderConfigRef{Name: "vs-cfg"}, Format: "ova"}}
			img.Status.RemoteBuildRef = &remoteRef

			providerPlugin := &fakeRemoteBuildPlugin{fakeRegistryPlugin: fakeRegistryPlugin{name: "vsphere"}}
			reg := plugin.NewRegistry(slog.Default())
			_ = reg.Register(providerPlugin)
			s := testScheme(t)
			c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.VMImage{}).WithObjects(img, provCfg).Build()
			r := &vmimage.VMImageReconciler{Client: c, Scheme: s, Registry: reg, Recorder: record.NewFakeRecorder(10)}

			if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "delete-policy", Namespace: "default"}}); err != nil {
				t.Fatalf("Reconcile: %v", err)
			}
			if providerPlugin.cleanupCalls != 1 || providerPlugin.cleanupRequest == nil {
				t.Fatalf("cleanup calls = %d", providerPlugin.cleanupCalls)
			}
			if got := providerPlugin.cleanupRequest.DeletePublishedImage; got != tc.want {
				t.Fatalf("DeletePublishedImage = %v, want %v", got, tc.want)
			}
		})
	}
}
