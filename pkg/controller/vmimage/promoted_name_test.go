package vmimage_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/controller/vmimage"
	"github.com/anwendt/imagebuilder/pkg/plugin"
	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
)

func promotedFixture(t *testing.T, p *fakeRemoteBuildPlugin, name string) (*vmimage.VMImageReconciler, func() *v1alpha1.VMImage) {
	t.Helper()
	provCfg := &v1alpha1.ProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "vs-cfg", Namespace: "default"},
		Spec:       v1alpha1.ProviderConfigSpec{Provider: "vsphere"},
	}
	remoteRef := "vsphere://remote-build/build-1?imageRef=item-1&verifyBoot=passed"
	img := newImg(name, "default", v1alpha1.PhaseReady)
	img.Annotations = map[string]string{v1alpha1.PromotedNameAnnotation: "img-v1-0-0"}
	img.Spec.Build.Mode = v1alpha1.BuildModeRemote
	img.Spec.Targets = []v1alpha1.TargetSpec{{ProviderConfigRef: v1alpha1.ProviderConfigRef{Name: "vs-cfg"}, Format: "ova"}}
	img.Status.RemoteBuildRef = &remoteRef
	reg := plugin.NewRegistry(slog.Default())
	_ = reg.Register(p)
	s := testScheme(t)
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.VMImage{}).WithObjects(img, provCfg).Build()
	r := &vmimage.VMImageReconciler{Client: c, Scheme: s, Registry: reg, Recorder: record.NewFakeRecorder(10)}
	get := func() *v1alpha1.VMImage {
		out := &v1alpha1.VMImage{}
		if err := c.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	return r, get
}

func reconcileTwice(t *testing.T, r *vmimage.VMImageReconciler, name string) ctrl.Result {
	t.Helper()
	// first pass adds the finalizer
	var res ctrl.Result
	for i := 0; i < 2; i++ {
		var err error
		res, err = r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: "default"}})
		if err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
	}
	return res
}

func TestReconcile_PromotedName_Applied(t *testing.T) {
	p := &fakeRemoteBuildPlugin{fakeRegistryPlugin: fakeRegistryPlugin{name: "vsphere"}, result: &platform.RemoteBuildResult{
		Done: true, Message: "renamed",
		Images: []platform.RemoteImageRef{{ImageRef: platform.ImageRef{ID: "item-1", Name: "img-v1-0-0"}}},
	}}
	r, get := promotedFixture(t, p, "promo-ok")
	reconcileTwice(t, r, "promo-ok")
	if p.lastRequest == nil || p.lastRequest.PublishedName != "img-v1-0-0" {
		t.Fatalf("request = %+v", p.lastRequest)
	}
	img := get()
	if img.Status.PromotedName != "img-v1-0-0" || img.Status.Phase != v1alpha1.PhaseReady {
		t.Fatalf("status = %+v", img.Status)
	}
	if conditionReason(img, v1alpha1.PromotedNameAppliedCondition) != "PromotedNameApplied" {
		t.Fatalf("conditions = %+v", img.Status.Conditions)
	}
	calls := p.remoteCalls
	reconcileTwice(t, r, "promo-ok")
	if p.remoteCalls != calls {
		t.Fatal("an applied promotion must not call the provider again")
	}
}

func TestReconcile_PromotedName_TerminalRefusalNotRetried(t *testing.T) {
	p := &fakeRemoteBuildPlugin{fakeRegistryPlugin: fakeRegistryPlugin{name: "vsphere"},
		remoteErr: errors.New("PublishedNameConflict: content library item \"img-v1-0-0\" already exists")}
	r, get := promotedFixture(t, p, "promo-conflict")
	reconcileTwice(t, r, "promo-conflict")
	img := get()
	if img.Status.PromotedName != "" || conditionReason(img, v1alpha1.PromotedNameAppliedCondition) != "PublishedNameConflict" {
		t.Fatalf("status = %+v", img.Status)
	}
	if img.Status.Phase != v1alpha1.PhaseReady {
		t.Fatalf("a refused promotion must not fail the image: %s", img.Status.Phase)
	}
	calls := p.remoteCalls
	reconcileTwice(t, r, "promo-conflict")
	if p.remoteCalls != calls {
		t.Fatal("a terminal refusal must not be retried")
	}
}

func TestReconcile_PromotedName_ProviderThatDoesNotRename(t *testing.T) {
	p := &fakeRemoteBuildPlugin{fakeRegistryPlugin: fakeRegistryPlugin{name: "vsphere"}, result: &platform.RemoteBuildResult{
		Done:   true,
		Images: []platform.RemoteImageRef{{ImageRef: platform.ImageRef{ID: "item-1", Name: "old-name"}}},
	}}
	r, get := promotedFixture(t, p, "promo-noop")
	reconcileTwice(t, r, "promo-noop")
	img := get()
	if img.Status.PromotedName != "" || !strings.Contains(conditionReason(img, v1alpha1.PromotedNameAppliedCondition), "NotApplied") {
		t.Fatalf("status = %+v", img.Status)
	}
}

func TestReconcile_NoPromotedNameDoesNothing(t *testing.T) {
	p := &fakeRemoteBuildPlugin{fakeRegistryPlugin: fakeRegistryPlugin{name: "vsphere"}}
	r, get := promotedFixture(t, p, "promo-none")
	img := get()
	img.Annotations = nil
	if err := r.Update(context.Background(), img); err != nil {
		t.Fatal(err)
	}
	reconcileTwice(t, r, "promo-none")
	if p.remoteCalls != 0 {
		t.Fatalf("remote calls = %d", p.remoteCalls)
	}
}
