package vmimage

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
	providererrors "github.com/anwendt/imagebuilder/pkg/provider/errors"
)

const promotedNameRetrying = "PromotedNameRetrying"

// reconcilePromotedName applies the imagebuilder.io/promoted-name annotation to
// a finished VMImage (ADR-013): the provider renames the published image in
// place, no rebuild. The result is recorded in status.promotedName and the
// condition PromotedNameApplied. Terminal refusals (conflict, provider that
// does not rename) are recorded once and not retried until the annotation
// changes; transient errors are retried.
func (r *VMImageReconciler) reconcilePromotedName(ctx context.Context, img *v1alpha1.VMImage, log *slog.Logger) (ctrl.Result, error) {
	want := img.PromotedName()
	if want == "" || want == img.Status.PromotedName {
		return ctrl.Result{}, nil
	}
	tag := "[" + want + "] "
	if cond := findCondition(img, v1alpha1.PromotedNameAppliedCondition); cond != nil &&
		cond.Status == metav1.ConditionFalse && cond.Reason != promotedNameRetrying && strings.HasPrefix(cond.Message, tag) {
		return ctrl.Result{}, nil
	}
	refuse := func(reason, message string) (ctrl.Result, error) {
		setCondition(img, v1alpha1.PromotedNameAppliedCondition, metav1.ConditionFalse, reason, tag+message)
		if err := r.Status().Update(ctx, img); err != nil {
			return ctrl.Result{}, fmt.Errorf("update promoted name status: %w", err)
		}
		r.recordEvent(img, corev1.EventTypeWarning, reason, "%s", message)
		return ctrl.Result{}, nil
	}

	if buildMode(img) != v1alpha1.BuildModeRemote || len(img.Spec.Targets) != 1 || img.Status.RemoteBuildRef == nil {
		return refuse("PublishedNameNotApplicable", "promoted name needs a finished remote build with one target")
	}
	target := img.Spec.Targets[0]
	providerName, err := r.providerNameForTarget(ctx, img.Namespace, target)
	if err != nil {
		return refuse(promotedNameRetrying, fmt.Sprintf("provider lookup failed: %v", err))
	}
	providerPlugin, providerOwned, err := r.providerPlugin(ctx, providerName)
	if err != nil {
		return refuse(promotedNameRetrying, fmt.Sprintf("provider %q is not available: %v", providerName, err))
	}
	if providerOwned {
		defer closeProviderPlugin(providerPlugin)
	}
	remotePlugin, ok := providerPlugin.(platform.RemoteBuildPlugin)
	if !ok {
		return refuse("PublishedNameNotApplicable", fmt.Sprintf("provider %q has no remote build support", providerName))
	}
	if err := r.initProviderForTarget(ctx, img.Namespace, target, providerPlugin); err != nil {
		return refuse(promotedNameRetrying, fmt.Sprintf("provider %q config rejected: %v", providerName, err))
	}
	req := remoteBuildRequest(img, target)
	req.PublishedName = want
	result, err := remotePlugin.ReconcileRemoteBuild(ctx, req)
	if err != nil {
		reason := promotedNameReason(err)
		if providererrors.IsTransient(err) {
			reason = promotedNameRetrying
		}
		res, uerr := refuse(reason, err.Error())
		if uerr != nil {
			return res, uerr
		}
		if reason == promotedNameRetrying {
			return ctrl.Result{RequeueAfter: requeueAfter}, nil
		}
		return ctrl.Result{}, nil
	}
	if result == nil || len(result.Images) == 0 || result.Images[0].ImageRef.Name != want {
		return refuse("PublishedNameNotApplied", fmt.Sprintf("provider %q did not apply the name", providerName))
	}
	img.Status.PromotedName = want
	setCondition(img, v1alpha1.PromotedNameAppliedCondition, metav1.ConditionTrue, "PromotedNameApplied", tag+result.Message)
	if err := r.Status().Update(ctx, img); err != nil {
		return ctrl.Result{}, fmt.Errorf("update promoted name status: %w", err)
	}
	r.recordEvent(img, corev1.EventTypeNormal, "PromotedNameApplied", "Published image renamed to %q", want)
	log.Info("promoted name applied", slog.String("promotedName", want))
	return ctrl.Result{}, nil
}

// promotedNameReason extracts the stable reason prefix ("Reason: text") of a
// provider error; unknown errors become PublishedNameFailed.
func promotedNameReason(err error) string {
	msg := err.Error()
	for _, reason := range []string{"PublishedNameConflict", "PublishedNameInvalid", "PublishedItemMissing", "PublishedNameNotApplicable"} {
		if strings.Contains(msg, reason+":") {
			return reason
		}
	}
	return "PublishedNameFailed"
}

func findCondition(img *v1alpha1.VMImage, condType string) *metav1.Condition {
	for i := range img.Status.Conditions {
		if img.Status.Conditions[i].Type == condType {
			return &img.Status.Conditions[i]
		}
	}
	return nil
}
