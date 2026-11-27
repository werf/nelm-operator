package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/yaml"

	"github.com/werf/logboek"

	"github.com/werf/nelm/v2/pkg/action"
	"github.com/werf/nelm/v2/pkg/common"
	"github.com/werf/nelm/v2/pkg/kube"
	"github.com/werf/nelm/v2/pkg/release"
	"github.com/werf/nelm/v2/pkg/resource/spec"

	sourcev1 "github.com/fluxcd/source-controller/api/v1"

	nelmv1alpha1 "github.com/werf/nelm-operator/api/v1alpha1"
	"github.com/werf/nelm-operator/internal/config"
	"github.com/werf/nelm-operator/internal/source"
	"github.com/werf/nelm-operator/internal/values"
)

const (
	ownershipMarkerKey   = "nelm.werf.io/owned-by"
	ownershipMarkerValue = "nelm-operator"

	reasonForeignChangeAdopted     = "ForeignChangeAdopted"
	reasonForeignChangeReconciled  = "ForeignChangeReconciled"
	reasonForeignUninstallRepaired = "ForeignUninstallRepaired"
)

// +kubebuilder:rbac:groups=nelm.werf.io,resources=releases,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=nelm.werf.io,resources=releases/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=nelm.werf.io,resources=releases/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=events,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;create;delete
// +kubebuilder:rbac:groups="*",resources="*",verbs="*"

type ReleaseReconciler struct {
	client.Client
	APIReader     client.Reader
	Scheme        *runtime.Scheme
	Config        config.OperatorConfig
	EventRecorder record.EventRecorder
}

func (r *ReleaseReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx = logboek.NewContext(ctx, logboek.DefaultLogger())
	log := logf.FromContext(ctx)

	var rel nelmv1alpha1.Release
	if err := r.Get(ctx, req.NamespacedName, &rel); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !rel.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, r.reconcileDelete(ctx, &rel)
	}

	if rel.Spec.Suspend {
		log.V(1).Info("Reconciliation suspended, skipping")
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&rel, nelmv1alpha1.ReleaseFinalizerName) {
		patch := client.MergeFrom(rel.DeepCopy())
		controllerutil.AddFinalizer(&rel, nelmv1alpha1.ReleaseFinalizerName)
		if err := r.Patch(ctx, &rel, patch); err != nil {
			return ctrl.Result{}, fmt.Errorf("add finalizer: %w", err)
		}
		return ctrl.Result{Requeue: true}, nil
	}

	chartRef, done, res, err := r.resolveChartRef(ctx, &rel)
	if done {
		return res, err
	}

	releaseName := rel.Name
	releaseNamespace := rel.GetReleaseNamespace()

	preRel, err := r.getRelease(ctx, &rel, releaseName, releaseNamespace)
	if err != nil {
		return r.handleFailure(ctx, &rel, false, fmt.Errorf("read release state: %w", err), nil, false)
	}
	foreignChange := detectForeignChange(rel.Status.Revision, preRel)

	tempDir, err := os.MkdirTemp(r.Config.TempDir, "nelm-reconcile-*")
	if err != nil {
		return r.handleFailure(ctx, &rel, false, fmt.Errorf("create temp directory: %w", err), nil, false)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	chartResult, err := source.ResolveChartRef(ctx, r.Client, r.Config.SourceAPIGroup, r.Config.SourceAPIVersion, chartRef, tempDir, r.Config.HTTPRetry, r.Config.HTTPTimeout)
	if err != nil {
		var notReady *source.SourceNotReadyError
		if errors.As(err, &notReady) {
			log.Info("Source not ready, waiting for watch event", "message", notReady.Message)
			r.projectStatusFromStorage(ctx, &rel, releaseName, releaseNamespace, preRel, false)
			if err := r.Status().Update(ctx, &rel); err != nil {
				return ctrl.Result{}, fmt.Errorf("update source-not-ready status: %w", err)
			}
			return ctrl.Result{}, nil
		}
		return r.handleFailure(ctx, &rel, false, fmt.Errorf("resolve chart source: %w", err), preRel, false)
	}

	if rel.Status.LastAttemptedArtifactDigest != chartResult.Digest {
		rel.Status.LastAttemptedArtifactDigest = chartResult.Digest
	}

	if rel.Status.LastAttemptedArtifactRevision != chartResult.Revision {
		rel.Status.LastAttemptedArtifactRevision = chartResult.Revision
	}

	return r.reconcileInstall(ctx, &rel, chartResult, tempDir, preRel, foreignChange)
}

// resolveChartRef drives the chart source phase machine for spec.chart and
// resolves either form of chart reference into a HelmChart to deploy from. A
// true done means the phase machine advanced and the caller must return res and
// err without reconciling further.
func (r *ReleaseReconciler) resolveChartRef(
	ctx context.Context,
	rel *nelmv1alpha1.Release,
) (*nelmv1alpha1.ChartSourceRef, bool, ctrl.Result, error) {
	fail := func(err error) (*nelmv1alpha1.ChartSourceRef, bool, ctrl.Result, error) {
		res, err := r.handleFailure(ctx, rel, false, err, nil, false)
		return nil, true, res, err
	}

	if rel.Spec.Chart == nil {
		// Cleanup chartSource on switching from spec.Chart to spec.chartRef.
		if rel.Status.LastAppliedChartSource != nil || rel.Status.CandidateChartSource != nil {
			if err := r.cleanupChartSourceRef(ctx, rel, rel.Status.LastAppliedChartSource); err != nil {
				return fail(fmt.Errorf("cleanup former spec.chart source: %w", err))
			}
			if err := r.cleanupChartSourceRef(ctx, rel, rel.Status.CandidateChartSource); err != nil {
				return fail(fmt.Errorf("cleanup former spec.chart source: %w", err))
			}
			rel.Status.LastAppliedChartSource = nil
			rel.Status.ChartSourcePhase = ""
			rel.Status.CandidateChartSource = nil
			if err := r.Status().Update(ctx, rel); err != nil {
				return nil, true, ctrl.Result{}, err
			}
			if err := r.cleanupHelmChart(ctx, rel); err != nil {
				return fail(fmt.Errorf("cleanup former spec.chart HelmChart: %w", err))
			}
			return nil, true, ctrl.Result{Requeue: true}, nil
		}

		chartRef := rel.Spec.ChartRef
		if chartRef.Namespace == "" {
			chartRef.Namespace = rel.Namespace
		}
		return chartRef, false, ctrl.Result{}, nil
	}

	expectedChartSource, err := source.BuildChartSourceFromRelease(r.Config.SourceAPIGroup, r.Config.SourceAPIVersion, rel)
	if err != nil {
		return fail(fmt.Errorf("build source from spec.chart: %w", err))
	}

	expectedChartSourceRef := &nelmv1alpha1.ChartSourceReference{
		Group:     r.Config.SourceAPIGroup,
		Version:   r.Config.SourceAPIVersion,
		Kind:      expectedChartSource.GetObjectKind().GroupVersionKind().Kind,
		Namespace: expectedChartSource.GetNamespace(),
		Name:      expectedChartSource.GetName(),
	}

	switch rel.Status.ChartSourcePhase {
	case "", nelmv1alpha1.ChartSourcePhaseReady:
		if !reflect.DeepEqual(rel.Status.LastAppliedChartSource, expectedChartSourceRef) {
			// TODO: make sense to mark Reconcile condition as True here.
			rel.Status.ChartSourcePhase = nelmv1alpha1.ChartSourcePhasePending
			rel.Status.CandidateChartSource = expectedChartSourceRef
			if err := r.Status().Update(ctx, rel); err != nil {
				return nil, true, ctrl.Result{}, err
			}
			return nil, true, ctrl.Result{Requeue: true}, nil
		}
	case nelmv1alpha1.ChartSourcePhasePending:
		// TODO: make sense to mark Reconcile condition as True here.
		if !reflect.DeepEqual(rel.Status.CandidateChartSource, expectedChartSourceRef) {
			rel.Status.CandidateChartSource = expectedChartSourceRef
			if err := r.Status().Update(ctx, rel); err != nil {
				return nil, true, ctrl.Result{}, err
			}
			return nil, true, ctrl.Result{Requeue: true}, nil
		}

		if err := r.ensureChartSourceRef(ctx, rel, expectedChartSource); err != nil {
			return fail(fmt.Errorf("ensure spec.chart source: %w", err))
		}

		rel.Status.ChartSourcePhase = nelmv1alpha1.ChartSourcePhaseDisconnecting
		if err := r.Status().Update(ctx, rel); err != nil {
			return nil, true, ctrl.Result{}, err
		}
		return nil, true, ctrl.Result{Requeue: true}, nil

	case nelmv1alpha1.ChartSourcePhaseDisconnecting:
		// TODO: make sense to mark Reconcile condition as True here.
		if rel.Status.LastAppliedChartSource != nil &&
			!reflect.DeepEqual(rel.Status.LastAppliedChartSource, rel.Status.CandidateChartSource) {
			if err := r.cleanupChartSourceRef(ctx, rel, rel.Status.LastAppliedChartSource); err != nil {
				return fail(fmt.Errorf("cleanup last applied chart source: %w", err))
			}
		}

		rel.Status.LastAppliedChartSource = rel.Status.CandidateChartSource.DeepCopy()
		rel.Status.ChartSourcePhase = nelmv1alpha1.ChartSourcePhaseReady
		if err := r.Status().Update(ctx, rel); err != nil {
			return nil, true, ctrl.Result{}, err
		}
		return nil, true, ctrl.Result{Requeue: true}, nil
	}

	chartRef, err := r.ensureHelmChart(ctx, rel, expectedChartSource.GetName())
	if err != nil {
		return fail(fmt.Errorf("ensure chart source HelmChart: %w", err))
	}

	return chartRef, false, ctrl.Result{}, nil
}

func (r *ReleaseReconciler) ensureChartSourceRef(ctx context.Context, rel *nelmv1alpha1.Release, chartSource client.Object) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		unstruct := &unstructured.Unstructured{}
		unstruct.SetGroupVersionKind(
			schema.GroupVersionKind{
				Group:   r.Config.SourceAPIGroup,
				Version: r.Config.SourceAPIVersion,
				Kind:    chartSource.GetObjectKind().GroupVersionKind().Kind,
			},
		)
		err := r.Get(ctx, client.ObjectKey{Namespace: chartSource.GetNamespace(), Name: chartSource.GetName()}, unstruct)
		if apierrors.IsNotFound(err) {
			annotations := chartSource.GetAnnotations()
			if annotations == nil {
				annotations = make(map[string]string)
			}
			annotations[nelmv1alpha1.SourceRefReleaseRefAnnotationName] = rel.Name
			chartSource.SetAnnotations(annotations)
			return r.Create(ctx, chartSource)
		} else if err != nil {
			return fmt.Errorf("get source %s/%s/%s: %w", chartSource.GetNamespace(), chartSource.GetObjectKind().GroupVersionKind().Kind, chartSource.GetName(), err)
		}

		annotations := unstruct.GetAnnotations()
		if annotations == nil {
			annotations = make(map[string]string)
		}

		releaseNames := getChartSourceReleaseRefNamesSlice(unstruct)
		if !slices.Contains(releaseNames, rel.Name) {
			releaseNames = append(releaseNames, rel.Name)
		}

		annotations[nelmv1alpha1.SourceRefReleaseRefAnnotationName] = strings.Join(releaseNames, ",")
		unstruct.SetAnnotations(annotations)

		return r.Update(ctx, unstruct)
	})
}

func (r *ReleaseReconciler) cleanupChartSourceRef(ctx context.Context, rel *nelmv1alpha1.Release, chartSourceRef *nelmv1alpha1.ChartSourceReference) error {
	if chartSourceRef == nil {
		return nil
	}

	var latestSource client.Object
	var latestReleaseNames []string

	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		unstruct := &unstructured.Unstructured{}
		unstruct.SetGroupVersionKind(schema.GroupVersionKind{
			Group:   r.Config.SourceAPIGroup,
			Version: r.Config.SourceAPIVersion,
			Kind:    chartSourceRef.Kind,
		})
		if err := r.Get(ctx, client.ObjectKey{Namespace: chartSourceRef.Namespace, Name: chartSourceRef.Name}, unstruct); err != nil {
			return client.IgnoreNotFound(err)
		}

		releaseNames := getChartSourceReleaseRefNamesSlice(unstruct)
		if !slices.Contains(releaseNames, rel.Name) {
			return nil
		} else {
			index := slices.Index(releaseNames, rel.Name)
			if index != -1 {
				releaseNames = slices.Delete(releaseNames, index, index+1)
			}
		}

		annotations := unstruct.GetAnnotations()

		if annotations == nil {
			annotations = make(map[string]string)
		}
		annotations[nelmv1alpha1.SourceRefReleaseRefAnnotationName] = strings.Join(releaseNames, ",")
		unstruct.SetAnnotations(annotations)

		if err := r.Update(ctx, unstruct); err != nil {
			return err
		}

		latestSource = unstruct
		latestReleaseNames = releaseNames

		return nil
	})

	if err != nil || latestSource == nil {
		return err
	}

	if len(latestReleaseNames) == 0 {
		resourceVersion, UID := latestSource.GetResourceVersion(), latestSource.GetUID()
		deleteOptions := &client.DeleteOptions{
			Preconditions: &metav1.Preconditions{
				ResourceVersion: &resourceVersion,
				UID:             &UID,
			},
		}
		err := r.Delete(ctx, latestSource, deleteOptions)
		if err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}

	return nil
}

func (r *ReleaseReconciler) ensureHelmChart(ctx context.Context, rel *nelmv1alpha1.Release, sourceName string) (*nelmv1alpha1.ChartSourceRef, error) {
	chart := rel.Spec.Chart
	if chart == nil {
		return nil, fmt.Errorf("spec.chart is not set")
	}

	var obj client.Object

	switch {
	case chart.GitRepositoryChartSource != nil:
		obj = source.BuildHelmChartForGitRepositorySource(r.Config.SourceAPIGroup, r.Config.SourceAPIVersion, rel, sourceName, chart.GitRepositoryChartSource)
	case chart.HelmRepositoryChartSource != nil:
		obj = source.BuildHelmChartForHelmRepositorySource(r.Config.SourceAPIGroup, r.Config.SourceAPIVersion, rel, sourceName, chart.HelmRepositoryChartSource)
	case chart.BucketChartSource != nil:
		obj = source.BuildHelmChartForBucketSource(r.Config.SourceAPIGroup, r.Config.SourceAPIVersion, rel, sourceName, chart.BucketChartSource)
	case chart.OCIRepositoryChartSource != nil:
		return &nelmv1alpha1.ChartSourceRef{
			APIVersion: r.Config.SourceAPIGroup + "/" + r.Config.SourceAPIVersion,
			Kind:       sourcev1.OCIRepositoryKind,
			Name:       sourceName,
			Namespace:  rel.Namespace,
		}, nil
	default:
		return nil, fmt.Errorf("no chart source configured: exactly one of git, repo, oci or bucket must be set")
	}

	if err := controllerutil.SetControllerReference(rel, obj, r.Scheme); err != nil {
		return nil, fmt.Errorf("set helm chart controller reference: %w", err)
	}

	// client.Client.Apply() needs a generated apply configuration, which the Flux
	// source-controller API module does not ship for its typed objects.
	//nolint:staticcheck // SA1019
	if err := r.Patch(ctx, obj, client.Apply, client.FieldOwner("nelm-operator"), client.ForceOwnership); err != nil {
		return nil, fmt.Errorf("apply helm chart %s %s/%s: %w", obj.GetObjectKind().GroupVersionKind().Kind, obj.GetNamespace(), obj.GetName(), err)
	}

	return &nelmv1alpha1.ChartSourceRef{
		APIVersion: r.Config.SourceAPIGroup + "/" + r.Config.SourceAPIVersion,
		Kind:       sourcev1.HelmChartKind,
		Namespace:  rel.Namespace,
		Name:       obj.GetName(),
	}, nil
}

func (r *ReleaseReconciler) cleanupHelmChart(ctx context.Context, rel *nelmv1alpha1.Release) error {
	unstruct := &unstructured.Unstructured{}
	unstruct.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   r.Config.SourceAPIGroup,
		Version: r.Config.SourceAPIVersion,
		Kind:    sourcev1.HelmChartKind,
	})

	helmChartName := source.GetHelmChartHashedName(rel.Namespace, rel.Name)
	unstruct.SetName(helmChartName)
	unstruct.SetNamespace(rel.Namespace)

	err := r.Delete(ctx, unstruct)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete HelmChart %s/%s: %w", rel.Namespace, helmChartName, err)
	}
	return nil
}

func getChartSourceReleaseRefNamesSlice(obj client.Object) []string {
	annotations := obj.GetAnnotations()
	if annotations == nil {
		return []string{}
	}
	val := annotations[nelmv1alpha1.SourceRefReleaseRefAnnotationName]
	return strings.Split(val, ",")
}

func (r *ReleaseReconciler) reconcileInstall(ctx context.Context, rel *nelmv1alpha1.Release, chartResult *source.ChartResult, tempDir string, preRel *action.ReleaseGetResultRelease, foreignChange bool) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	if rel.Status.ObservedGeneration != rel.Generation {
		rel.Status.LastActionFailures = 0
	}

	releaseName := rel.Name
	releaseNamespace := rel.GetReleaseNamespace()

	resolvedValues, err := values.Resolve(ctx, r.Client, rel, tempDir)
	if err != nil {
		return r.handleFailure(ctx, rel, false, fmt.Errorf("resolve values: %w", err), preRel, false)
	}
	resolvedValues.ChartValuesFromValuesFiles = chartResult.ValuesFilesMerged

	planOpts, err := r.buildPlanInstallOptions(rel, chartResult.ChartPath, tempDir, resolvedValues)
	if err != nil {
		return r.handleFailure(ctx, rel, false, fmt.Errorf("build plan install options: %w", err), preRel, false)
	}
	planArtifact, planErr := action.ReleasePlanInstall(ctx, releaseName, releaseNamespace, planOpts)

	if planErr == nil {
		if preRel != nil && preRel.Labels[ownershipMarkerKey] != ownershipMarkerValue {
			if err := r.stampOwnershipMarker(ctx, rel, releaseName, releaseNamespace, preRel.Revision); err != nil {
				return r.handleFailure(ctx, rel, false, fmt.Errorf("stamp ownership marker: %w", err), preRel, false)
			}
		}
		if foreignChange && preRel != nil {
			r.emitEvent(rel, corev1.EventTypeNormal, reasonForeignChangeAdopted,
				fmt.Sprintf("Adopted foreign release revision %d matching desired state", preRel.Revision))
		}
		log.Info("No changes detected, release is up to date")
		return r.handleSuccess(ctx, rel, releaseName, releaseNamespace, preRel, false)
	}

	if !errors.Is(planErr, action.ErrResourceChangesPlanned) && !errors.Is(planErr, action.ErrReleaseInstallPlanned) {
		return r.handleFailure(ctx, rel, false, fmt.Errorf("plan install: %w", planErr), preRel, false)
	}

	installOpts, err := r.buildInstallOptions(rel, chartResult.ChartPath, tempDir, resolvedValues)
	if err != nil {
		return r.handleFailure(ctx, rel, false, fmt.Errorf("build install options: %w", err), preRel, false)
	}
	installOpts.LegacyPlanArtifact = planArtifact
	installOpts.PlanArtifactLifetime = 10 * time.Minute

	if _, err := action.ReleaseInstall(ctx, releaseName, releaseNamespace, installOpts); err != nil {
		return r.handleFailure(ctx, rel, true, fmt.Errorf("install release: %w", err), nil, true)
	}

	if foreignChange {
		if preRel != nil {
			r.emitEvent(rel, corev1.EventTypeWarning, reasonForeignChangeReconciled,
				"Reconciled foreign release change back to desired state")
		} else {
			r.emitEvent(rel, corev1.EventTypeWarning, reasonForeignUninstallRepaired,
				"Reinstalled release after foreign uninstall")
		}
	}

	rel.Status.LastAction = "install"
	return r.handleSuccess(ctx, rel, releaseName, releaseNamespace, nil, true)
}

// getRelease reads the latest stored release revision. A missing release is
// reported as (nil, nil) rather than an error so callers can treat absence as
// a first-time deploy or a foreign uninstall.
func (r *ReleaseReconciler) getRelease(ctx context.Context, rel *nelmv1alpha1.Release, releaseName, releaseNamespace string) (*action.ReleaseGetResultRelease, error) {
	result, err := action.ReleaseGet(ctx, releaseName, releaseNamespace, action.ReleaseGetOptions{
		KubeConnectionOptions:       r.buildKubeConnectionOptions(rel),
		OutputNoPrint:               true,
		ReleaseStorageDriver:        r.Config.ReleaseStorageDriver,
		ReleaseStorageSQLConnection: r.Config.ReleaseStorageSQLConnection,
		Revision:                    0,
	})
	if err != nil {
		var notFound *action.ReleaseNotFoundError
		if errors.As(err, &notFound) {
			return nil, nil
		}
		return nil, err
	}
	return result.Release, nil
}

// detectForeignChange reports whether the current storage state diverged from
// what the operator last recorded. A release with no recorded revision is a
// first-time adoption, never a foreign change. A higher storage revision or a
// latest revision missing the ownership marker (helm does not carry custom
// labels onto a new revision) both indicate an out-of-band change.
func detectForeignChange(recordedRevision int, rel *action.ReleaseGetResultRelease) bool {
	if recordedRevision == 0 {
		return false
	}
	if rel == nil {
		return true
	}
	if rel.Revision > recordedRevision {
		return true
	}
	return rel.Labels[ownershipMarkerKey] != ownershipMarkerValue
}

// stampOwnershipMarker merges the ownership marker into the release storage
// labels via nelm, without creating a new revision. It works across all
// storage drivers (secret, configmap, sql, memory).
func (r *ReleaseReconciler) stampOwnershipMarker(ctx context.Context, rel *nelmv1alpha1.Release, releaseName, releaseNamespace string, revision int) error {
	log := logf.FromContext(ctx)

	kubeConfig, err := kube.NewKubeConfig(ctx, kube.KubeConfigOptions{
		KubeConnectionOptions: r.buildKubeConnectionOptions(rel),
		KubeContextNamespace:  releaseNamespace,
	})
	if err != nil {
		return fmt.Errorf("construct kube config: %w", err)
	}

	clientFactory, err := kube.NewClientFactory(ctx, kubeConfig)
	if err != nil {
		return fmt.Errorf("construct kube client factory: %w", err)
	}

	releaseStorage, err := release.NewReleaseStorage(ctx, releaseNamespace, r.Config.ReleaseStorageDriver, clientFactory, release.ReleaseStorageOptions{
		SQLConnection: r.Config.ReleaseStorageSQLConnection,
	})
	if err != nil {
		return fmt.Errorf("construct release storage: %w", err)
	}

	if err := releaseStorage.UpdateLabels(ctx, releaseName, revision, map[string]string{ownershipMarkerKey: ownershipMarkerValue}); err != nil {
		return fmt.Errorf("update release labels: %w", err)
	}

	log.Info("Stamped ownership marker on adopted release", "revision", revision)
	return nil
}

// projectStatusFromStorage recomputes release-derived status fields from the
// current stored release. When refetch is false the caller-supplied release is
// used as-is (nil means the release is absent, so the fields are cleared);
// when true a fresh read is issued and, on read error, prior fields are left
// untouched rather than failing the reconcile.
func (r *ReleaseReconciler) projectStatusFromStorage(ctx context.Context, rel *nelmv1alpha1.Release, releaseName, releaseNamespace string, captured *action.ReleaseGetResultRelease, refetch bool) {
	log := logf.FromContext(ctx)

	current := captured
	if refetch {
		var err error
		current, err = r.getRelease(ctx, rel, releaseName, releaseNamespace)
		if err != nil {
			log.Error(err, "Failed to project status from release storage")
			return
		}
	}

	if current == nil {
		rel.Status.Revision = 0
		rel.Status.RevisionStatus = ""
		return
	}

	rel.Status.Revision = current.Revision
	rel.Status.RevisionStatus = string(current.Status)
}

func (r *ReleaseReconciler) emitEvent(rel *nelmv1alpha1.Release, eventtype, reason, message string) {
	if r.EventRecorder == nil {
		return
	}
	r.EventRecorder.Event(rel, eventtype, reason, message)
}

func (r *ReleaseReconciler) reconcileDelete(ctx context.Context, rel *nelmv1alpha1.Release) error {
	if !controllerutil.ContainsFinalizer(rel, nelmv1alpha1.ReleaseFinalizerName) {
		return nil
	}

	r.setCondition(rel, metav1.Condition{
		Type:               "Reconciling",
		Status:             metav1.ConditionTrue,
		ObservedGeneration: rel.Generation,
		Reason:             "Uninstalling",
		Message:            "Uninstalling release",
	})
	rel.Status.ObservedGeneration = rel.Generation
	if err := r.Status().Update(ctx, rel); err != nil {
		return fmt.Errorf("update uninstalling status: %w", err)
	}

	if timeout := rel.GetUninstallTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	releaseName := rel.Name
	releaseNamespace := rel.GetReleaseNamespace()

	var ns corev1.Namespace
	err := r.APIReader.Get(ctx, client.ObjectKey{Name: releaseNamespace}, &ns)
	if client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("get release namespace: %w", err)
	}
	nsExists := err == nil
	nsTerminating := nsExists && !ns.DeletionTimestamp.IsZero()

	// An earlier attempt of this deletion already uninstalled. Running it again
	// can fail for good once that attempt deleted the namespace, e.g. because the
	// release service account lost its namespace-local permissions.
	if rel.Status.LastAction != "uninstall" {
		if err := r.uninstall(ctx, rel, releaseName, releaseNamespace, nsTerminating); err != nil {
			return err
		}

		rel.Status.LastAction = "uninstall"
		if err := r.Status().Update(ctx, rel); err != nil {
			return fmt.Errorf("update uninstall status: %w", err)
		}
	}

	if rel.Status.LastAppliedChartSource != nil {
		if err := r.cleanupChartSourceRef(ctx, rel, rel.Status.LastAppliedChartSource); err != nil {
			return fmt.Errorf("delete inline source ref on delete reconcile: %w", err)
		}
	}

	if deletesOwnNamespace(rel) && nsExists && !nsTerminating {
		if err := r.deleteReleaseNamespace(ctx, rel, releaseNamespace); err != nil {
			return fmt.Errorf("delete release namespace: %w", err)
		}
	}

	patch := client.MergeFrom(rel.DeepCopy())
	controllerutil.RemoveFinalizer(rel, nelmv1alpha1.ReleaseFinalizerName)
	if err := r.Patch(ctx, rel, patch); err != nil {
		return fmt.Errorf("remove finalizer: %w", err)
	}

	return nil
}

func (r *ReleaseReconciler) uninstall(ctx context.Context, rel *nelmv1alpha1.Release, releaseName, releaseNamespace string, nsTerminating bool) error {
	tempDir, err := os.MkdirTemp(r.Config.TempDir, "nelm-uninstall-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	uninstallOpts, err := r.buildUninstallOptions(rel, tempDir)
	if err != nil {
		return fmt.Errorf("build uninstall options: %w", err)
	}

	// Nelm gets or creates its lock ConfigMap in the release namespace, and a
	// terminating namespace rejects the create. An existing one is still used, as
	// someone may hold the lock.
	if nsTerminating {
		var lockConfigMap corev1.ConfigMap
		lockErr := r.APIReader.Get(ctx, client.ObjectKey{Namespace: releaseNamespace, Name: common.LockConfigMapName}, &lockConfigMap)
		if client.IgnoreNotFound(lockErr) != nil {
			return fmt.Errorf("get release lock config map: %w", lockErr)
		}
		uninstallOpts.LegacyNoReleaseLock = apierrors.IsNotFound(lockErr)
	}

	if err := action.ReleaseUninstall(ctx, releaseName, releaseNamespace, uninstallOpts); err != nil {
		return fmt.Errorf("uninstall release: %w", err)
	}

	return nil
}

// deleteReleaseNamespace deletes the namespace the way Nelm does with
// DeleteReleaseNamespace, as the same user, but does not wait for it to go away.
func (r *ReleaseReconciler) deleteReleaseNamespace(ctx context.Context, rel *nelmv1alpha1.Release, namespace string) error {
	kubeConfig, err := kube.NewKubeConfig(ctx, kube.KubeConfigOptions{
		KubeConnectionOptions: r.buildKubeConnectionOptions(rel),
		KubeContextNamespace:  namespace,
	})
	if err != nil {
		return fmt.Errorf("construct kube config: %w", err)
	}

	staticClient, err := kube.NewStaticKubeClientFromKubeConfig(kubeConfig)
	if err != nil {
		return fmt.Errorf("construct kube client: %w", err)
	}

	propagation := metav1.DeletePropagationForeground
	err = staticClient.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{
		PropagationPolicy: &propagation,
	})

	return client.IgnoreNotFound(err)
}

func (r *ReleaseReconciler) handleSuccess(ctx context.Context, rel *nelmv1alpha1.Release, releaseName, releaseNamespace string, captured *action.ReleaseGetResultRelease, refetch bool) (ctrl.Result, error) {
	r.projectStatusFromStorage(ctx, rel, releaseName, releaseNamespace, captured, refetch)

	rel.Status.LastActionFailures = 0
	rel.Status.ObservedGeneration = rel.Generation

	r.setCondition(rel, metav1.Condition{
		Type:               "Ready",
		Status:             metav1.ConditionTrue,
		ObservedGeneration: rel.Generation,
		Reason:             "InstallSucceeded",
		Message:            fmt.Sprintf("Release install complete, revision %d", rel.Status.Revision),
	})
	r.setCondition(rel, metav1.Condition{
		Type:               "Reconciling",
		Status:             metav1.ConditionFalse,
		ObservedGeneration: rel.Generation,
		Reason:             "Succeeded",
	})
	r.setCondition(rel, metav1.Condition{
		Type:               "Stalled",
		Status:             metav1.ConditionFalse,
		ObservedGeneration: rel.Generation,
		Reason:             "Succeeded",
	})

	if err := r.Status().Update(ctx, rel); err != nil {
		return ctrl.Result{}, fmt.Errorf("update success status: %w", err)
	}

	return ctrl.Result{RequeueAfter: rel.Spec.Interval.Duration}, nil
}

func (r *ReleaseReconciler) handleFailure(ctx context.Context, rel *nelmv1alpha1.Release, installAttempted bool, reconcileErr error, captured *action.ReleaseGetResultRelease, refetch bool) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	r.projectStatusFromStorage(ctx, rel, rel.Name, rel.GetReleaseNamespace(), captured, refetch)

	rel.Status.LastActionFailures++
	rel.Status.ObservedGeneration = rel.Generation

	maxRetries := 0
	if rel.Spec.Install != nil {
		maxRetries = rel.Spec.Install.Retries
	}

	if rel.Status.LastActionFailures > maxRetries {
		if installAttempted && rel.Spec.Install != nil && rel.Spec.Install.AutoRollback {
			log.Info("Retries exhausted, attempting auto-rollback")
			r.attemptRollback(ctx, rel)
		}

		r.setCondition(rel, metav1.Condition{
			Type:               "Stalled",
			Status:             metav1.ConditionTrue,
			ObservedGeneration: rel.Generation,
			Reason:             "RetriesExhausted",
			Message:            reconcileErr.Error(),
		})
		r.setCondition(rel, metav1.Condition{
			Type:               "Ready",
			Status:             metav1.ConditionFalse,
			ObservedGeneration: rel.Generation,
			Reason:             "InstallFailed",
			Message:            reconcileErr.Error(),
		})
		r.setCondition(rel, metav1.Condition{
			Type:               "Reconciling",
			Status:             metav1.ConditionFalse,
			ObservedGeneration: rel.Generation,
			Reason:             "RetriesExhausted",
		})

		if err := r.Status().Update(ctx, rel); err != nil {
			return ctrl.Result{}, fmt.Errorf("update stalled status: %w", err)
		}

		return ctrl.Result{}, nil
	}

	r.setCondition(rel, metav1.Condition{
		Type:               "Ready",
		Status:             metav1.ConditionFalse,
		ObservedGeneration: rel.Generation,
		Reason:             "InstallFailed",
		Message:            reconcileErr.Error(),
	})
	r.setCondition(rel, metav1.Condition{
		Type:               "Reconciling",
		Status:             metav1.ConditionTrue,
		ObservedGeneration: rel.Generation,
		Reason:             "RetryPending",
		Message:            fmt.Sprintf("Retry %d of %d", rel.Status.LastActionFailures, maxRetries),
	})
	r.setCondition(rel, metav1.Condition{
		Type:               "Stalled",
		Status:             metav1.ConditionFalse,
		ObservedGeneration: rel.Generation,
		Reason:             "RetryPending",
	})

	if err := r.Status().Update(ctx, rel); err != nil {
		return ctrl.Result{}, fmt.Errorf("update failure status: %w", err)
	}

	backoff := min(time.Duration(1<<rel.Status.LastActionFailures)*15*time.Second, 5*time.Minute)

	return ctrl.Result{RequeueAfter: backoff}, nil
}

func (r *ReleaseReconciler) attemptRollback(ctx context.Context, rel *nelmv1alpha1.Release) {
	log := logf.FromContext(ctx)

	tempDir, err := os.MkdirTemp(r.Config.TempDir, "nelm-rollback-*")
	if err != nil {
		log.Error(err, "Failed to create temp dir for rollback")
		return
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	rollbackOpts, err := r.buildRollbackOptions(rel, tempDir)
	if err != nil {
		log.Error(err, "Auto-rollback failed")
		return
	}
	releaseName := rel.Name
	releaseNamespace := rel.GetReleaseNamespace()

	if err := action.ReleaseRollback(ctx, releaseName, releaseNamespace, rollbackOpts); err != nil {
		log.Error(err, "Auto-rollback failed")
	} else {
		log.Info("Auto-rollback succeeded")
		rel.Status.LastAction = "rollback"
		r.projectStatusFromStorage(ctx, rel, releaseName, releaseNamespace, nil, true)
	}
}

func (r *ReleaseReconciler) buildKubeConnectionOptions(rel *nelmv1alpha1.Release) common.KubeConnectionOptions {
	const (
		inClusterCAPath    = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
		inClusterTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	)

	apiServerHost := os.Getenv("KUBERNETES_SERVICE_HOST")
	apiServerPort := os.Getenv("KUBERNETES_SERVICE_PORT")
	if apiServerPort == "" {
		apiServerPort = "443"
	}

	options := common.KubeConnectionOptions{
		KubeAPIServerAddress: "https://" + net.JoinHostPort(apiServerHost, apiServerPort),
		KubeTLSCAPath:        inClusterCAPath,
		KubeBearerTokenPath:  inClusterTokenPath,
		KubeQPSLimit:         r.Config.KubeQPSLimit,
		KubeBurstLimit:       r.Config.KubeBurstLimit,
		KubeRequestTimeout:   r.Config.KubeRequestTimeout,
	}

	var serviceAccount string

	if r.Config.DefaultServiceAccountName != "" {
		serviceAccount = r.Config.DefaultServiceAccountName
	}

	if rel.Spec.ServiceAccountName != "" {
		serviceAccount = rel.Spec.ServiceAccountName
	}

	if serviceAccount != "" {
		user := fmt.Sprintf("system:serviceaccount:%s:%s", rel.GetReleaseNamespace(), serviceAccount)
		options.KubeImpersonateUser = user
	}

	return options
}

func (r *ReleaseReconciler) buildTrackingOptions(rel *nelmv1alpha1.Release) common.TrackingOptions {
	opts := common.TrackingOptions{
		NoProgressTablePrint: true,
		NoPodLogs:            true,
	}

	if rel.Spec.Tracking != nil {
		opts.TrackReadinessTimeout = rel.Spec.Tracking.ReadinessTimeout.Duration
		opts.TrackCreationTimeout = rel.Spec.Tracking.CreationTimeout.Duration
		opts.TrackDeletionTimeout = rel.Spec.Tracking.DeletionTimeout.Duration
		opts.NoPodLogs = !rel.Spec.Tracking.PodLogs
		if rel.Spec.Tracking.FinalTracking != nil {
			opts.NoFinalTracking = !*rel.Spec.Tracking.FinalTracking
		}
	}

	return opts
}

func (r *ReleaseReconciler) buildValidationOptions(rel *nelmv1alpha1.Release) common.ResourceValidationOptions {
	opts := common.ResourceValidationOptions{
		ValidationSchemaCacheLifetime: common.DefaultResourceValidationCacheLifetime,
	}

	if rel.Spec.Validation == nil {
		return opts
	}

	v := rel.Spec.Validation
	opts.NoResourceValidation = v.NoResourceValidation
	opts.NoValuesSchemaValidation = v.NoValuesSchemaValidation
	opts.ValidationSkip = v.Skip
	opts.ValidationExtraSchemas = v.ExtraSchemas
	if v.SchemaCacheLifetime.Duration > 0 {
		opts.ValidationSchemaCacheLifetime = v.SchemaCacheLifetime.Duration
	}

	return opts
}

func (r *ReleaseReconciler) buildRuntimeOptions(rel *nelmv1alpha1.Release, tempDir string) (common.ReleaseInstallRuntimeOptions, error) {
	opts := common.ReleaseInstallRuntimeOptions{
		ResourceValidationOptions:   r.buildValidationOptions(rel),
		ExtraAnnotations:            rel.Spec.ExtraAnnotations,
		ExtraLabels:                 rel.Spec.ExtraLabels,
		ExtraRuntimeAnnotations:     rel.Spec.RuntimeAnnotations,
		ExtraRuntimeLabels:          rel.Spec.RuntimeLabels,
		ReleaseInfoAnnotations:      rel.Spec.ReleaseInfoAnnotations,
		ReleaseLabels:               ownershipLabels(rel.Spec.ReleaseLabels),
		ReleaseStorageDriver:        r.Config.ReleaseStorageDriver,
		ReleaseStorageSQLConnection: r.Config.ReleaseStorageSQLConnection,
		ForceAdoption:               true,
	}

	files, err := patchesFiles(rel.Spec.RenderPatches, rel.Spec.DiffPatches, tempDir)
	if err != nil {
		return common.ReleaseInstallRuntimeOptions{}, err
	}
	opts.PatchesFiles = files

	if rel.Spec.Install != nil {
		install := rel.Spec.Install
		opts.NoInstallStandaloneCRDs = install.NoInstallCRDs
		opts.DefaultDeletePropagation = install.DeletePropagation
		opts.ForceAdoption = !install.NoForceAdoption
		opts.NoRemoveManualChanges = install.NoRemoveManualChanges
		opts.DefaultPatchesDisable = install.NoDefaultPatches
	}

	return opts, nil
}

func patchesFiles(renderPatches, diffPatches []nelmv1alpha1.Patch, tempDir string) ([]string, error) {
	patchesFile, err := writePatchesFile(renderPatches, diffPatches, tempDir)
	if err != nil {
		return nil, fmt.Errorf("write patches file: %w", err)
	}
	if patchesFile == "" {
		return nil, nil
	}

	return []string{patchesFile}, nil
}

func writePatchesFile(renderPatches, diffPatches []nelmv1alpha1.Patch, tempDir string) (string, error) {
	if len(renderPatches) == 0 && len(diffPatches) == 0 {
		return "", nil
	}

	file := spec.PatchesFile{
		RenderPatches: specPatches(renderPatches),
		DiffPatches:   specPatches(diffPatches),
	}

	data, err := yaml.Marshal(file)
	if err != nil {
		return "", fmt.Errorf("marshal patches: %w", err)
	}

	f, err := os.CreateTemp(tempDir, "patches-*.yaml")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = f.Close() }()

	if _, err := f.Write(data); err != nil {
		return "", fmt.Errorf("write temp file: %w", err)
	}

	return f.Name(), nil
}

func specPatches(patches []nelmv1alpha1.Patch) []spec.Patch {
	if len(patches) == 0 {
		return nil
	}

	result := make([]spec.Patch, 0, len(patches))
	for _, p := range patches {
		result = append(result, spec.Patch{
			Match: spec.ResourceMatcher{
				Kinds:       p.Match.Kinds,
				Names:       p.Match.Names,
				Namespaces:  p.Match.Namespaces,
				Groups:      p.Match.Groups,
				Versions:    p.Match.Versions,
				Charts:      p.Match.Charts,
				Labels:      p.Match.Labels,
				Annotations: p.Match.Annotations,
			},
			Type:  spec.PatchType(p.Type),
			Patch: p.Patch,
		})
	}

	return result
}

// ownershipLabels returns a fresh label map carrying the user-supplied release
// labels with the ownership marker forced on, without mutating the input map.
func ownershipLabels(userLabels map[string]string) map[string]string {
	merged := make(map[string]string, len(userLabels)+1)
	maps.Copy(merged, userLabels)
	merged[ownershipMarkerKey] = ownershipMarkerValue
	return merged
}

func (r *ReleaseReconciler) buildValuesOptions(rel *nelmv1alpha1.Release, resolvedValues *values.ResolvedValues) common.ValuesOptions {
	opts := common.ValuesOptions{
		ValuesFiles: resolvedValues.ValuesFiles,
		RootSetJSON: rel.Spec.SetRootContextJSON,
	}

	// The merged valuesFiles exclude the chart defaults under noDefaultValues
	// already (see the HelmChart builders), so keep them.
	opts.DefaultValuesDisable = rel.Spec.NoDefaultValues && !resolvedValues.ChartValuesFromValuesFiles

	return opts
}

func (r *ReleaseReconciler) buildSecretValuesOptions(rel *nelmv1alpha1.Release, resolvedValues *values.ResolvedValues) common.SecretValuesOptions {
	opts := common.SecretValuesOptions{
		SecretKey:         resolvedValues.SecretKey,
		SecretValuesFiles: resolvedValues.SecretValuesFiles,
	}

	opts.DefaultSecretValuesDisable = rel.Spec.NoDefaultSecretValues

	return opts
}

func (r *ReleaseReconciler) buildPlanInstallOptions(rel *nelmv1alpha1.Release, chartPath string, tempDir string, resolvedValues *values.ResolvedValues) (action.ReleasePlanInstallOptions, error) {
	runtimeOpts, err := r.buildRuntimeOptions(rel, tempDir)
	if err != nil {
		return action.ReleasePlanInstallOptions{}, err
	}

	return action.ReleasePlanInstallOptions{
		KubeConnectionOptions:        r.buildKubeConnectionOptions(rel),
		ReleaseInstallRuntimeOptions: runtimeOpts,
		ValuesOptions:                r.buildValuesOptions(rel, resolvedValues),
		SecretValuesOptions:          r.buildSecretValuesOptions(rel, resolvedValues),

		Chart:                   chartPath,
		ChartAppVersion:         rel.Spec.AppVersion,
		ChartProvenanceKeyring:  resolvedValues.ProvenanceKeyringPath,
		ChartProvenanceStrategy: provenanceStrategy(rel),
		NodeBinaryPath:          r.Config.NodeBinaryPath,
		ErrorIfChangesPlanned:   true,
		NetworkParallelism:      r.Config.NetworkParallelism,
		NoFinalTracking:         r.buildTrackingOptions(rel).NoFinalTracking,
		TemplatesAllowDNS:       installTemplatesAllowDNS(rel),
		TempDirPath:             tempDir,
		Timeout:                 rel.GetInstallTimeout(),
	}, nil
}

func (r *ReleaseReconciler) buildInstallOptions(rel *nelmv1alpha1.Release, chartPath string, tempDir string, resolvedValues *values.ResolvedValues) (action.ReleaseInstallOptions, error) {
	runtimeOpts, err := r.buildRuntimeOptions(rel, tempDir)
	if err != nil {
		return action.ReleaseInstallOptions{}, err
	}

	opts := action.ReleaseInstallOptions{
		KubeConnectionOptions:        r.buildKubeConnectionOptions(rel),
		ReleaseInstallRuntimeOptions: runtimeOpts,
		TrackingOptions:              r.buildTrackingOptions(rel),
		ValuesOptions:                r.buildValuesOptions(rel, resolvedValues),
		SecretValuesOptions:          r.buildSecretValuesOptions(rel, resolvedValues),

		Chart:                   chartPath,
		ChartAppVersion:         rel.Spec.AppVersion,
		ChartProvenanceKeyring:  resolvedValues.ProvenanceKeyringPath,
		ChartProvenanceStrategy: provenanceStrategy(rel),
		NodeBinaryPath:          r.Config.NodeBinaryPath,
		NetworkParallelism:      r.Config.NetworkParallelism,
		TemplatesAllowDNS:       installTemplatesAllowDNS(rel),
		TempDirPath:             tempDir,
		Timeout:                 rel.GetInstallTimeout(),
	}

	if rel.Spec.ReleaseStorage != nil {
		opts.ReleaseHistoryLimit = rel.Spec.ReleaseStorage.HistoryLimit
	}

	return opts, nil
}

func (r *ReleaseReconciler) buildRollbackOptions(rel *nelmv1alpha1.Release, tempDir string) (action.ReleaseRollbackOptions, error) {
	files, err := patchesFiles(nil, rel.Spec.DiffPatches, tempDir)
	if err != nil {
		return action.ReleaseRollbackOptions{}, err
	}

	opts := action.ReleaseRollbackOptions{
		PatchesFiles:                files,
		KubeConnectionOptions:       r.buildKubeConnectionOptions(rel),
		ResourceValidationOptions:   r.buildValidationOptions(rel),
		TrackingOptions:             r.buildTrackingOptions(rel),
		ReleaseStorageDriver:        r.Config.ReleaseStorageDriver,
		ReleaseStorageSQLConnection: r.Config.ReleaseStorageSQLConnection,
		NetworkParallelism:          r.Config.NetworkParallelism,
		TempDirPath:                 tempDir,
		Timeout:                     rel.GetRollbackTimeout(),
		ExtraRuntimeAnnotations:     rel.Spec.RuntimeAnnotations,
		ExtraRuntimeLabels:          rel.Spec.RuntimeLabels,
		ReleaseInfoAnnotations:      rel.Spec.ReleaseInfoAnnotations,
		ReleaseLabels:               ownershipLabels(rel.Spec.ReleaseLabels),
		ForceAdoption:               true,
		Revision:                    0,
	}

	if rel.Spec.ReleaseStorage != nil {
		opts.ReleaseHistoryLimit = rel.Spec.ReleaseStorage.HistoryLimit
	}

	if rel.Spec.Rollback != nil {
		rb := rel.Spec.Rollback
		opts.DefaultDeletePropagation = rb.DeletePropagation
		opts.ForceAdoption = !rb.NoForceAdoption
		opts.NoRemoveManualChanges = rb.NoRemoveManualChanges
		opts.DefaultPatchesDisable = rb.NoDefaultPatches
	}

	return opts, nil
}

func (r *ReleaseReconciler) buildUninstallOptions(rel *nelmv1alpha1.Release, tempDir string) (action.ReleaseUninstallOptions, error) {
	files, err := patchesFiles(nil, rel.Spec.DiffPatches, tempDir)
	if err != nil {
		return action.ReleaseUninstallOptions{}, err
	}

	opts := action.ReleaseUninstallOptions{
		PatchesFiles:                files,
		KubeConnectionOptions:       r.buildKubeConnectionOptions(rel),
		TrackingOptions:             r.buildTrackingOptions(rel),
		ReleaseStorageDriver:        r.Config.ReleaseStorageDriver,
		ReleaseStorageSQLConnection: r.Config.ReleaseStorageSQLConnection,
		NetworkParallelism:          r.Config.NetworkParallelism,
		TempDirPath:                 tempDir,
		Timeout:                     rel.GetUninstallTimeout(),
	}

	if rel.Spec.ReleaseStorage != nil {
		opts.ReleaseHistoryLimit = rel.Spec.ReleaseStorage.HistoryLimit
	}

	if rel.Spec.Uninstall != nil {
		un := rel.Spec.Uninstall
		opts.DeleteReleaseNamespace = un.DeleteNamespace && !deletesOwnNamespace(rel)
		opts.DefaultDeletePropagation = un.DeletePropagation
		opts.NoRemoveManualChanges = un.NoRemoveManualChanges
		opts.DefaultPatchesDisable = un.NoDefaultPatches
	}

	return opts, nil
}

// deletesOwnNamespace reports whether uninstall must delete the namespace the
// Release itself lives in. Nelm would wait for that namespace to disappear, which
// cannot happen while the Release still carries its finalizer, so the operator
// deletes it itself without waiting.
func deletesOwnNamespace(rel *nelmv1alpha1.Release) bool {
	return rel.Spec.Uninstall != nil && rel.Spec.Uninstall.DeleteNamespace && rel.GetReleaseNamespace() == rel.Namespace
}

func (r *ReleaseReconciler) setCondition(rel *nelmv1alpha1.Release, condition metav1.Condition) {
	meta.SetStatusCondition(&rel.Status.Conditions, condition)
}

func provenanceStrategy(rel *nelmv1alpha1.Release) string {
	if rel.Spec.Provenance != nil {
		return rel.Spec.Provenance.Strategy
	}
	return ""
}

func installTemplatesAllowDNS(rel *nelmv1alpha1.Release) bool {
	if rel.Spec.Install != nil {
		return rel.Spec.Install.TemplatesAllowDNS
	}
	return false
}
