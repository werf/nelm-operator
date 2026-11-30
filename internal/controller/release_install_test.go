package controller

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/werf/logboek"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/werf/nelm/v2/pkg/action"
	"github.com/werf/nelm/v2/pkg/common"

	nelmv1alpha1 "github.com/werf/nelm-operator/api/v1alpha1"
	"github.com/werf/nelm-operator/internal/values"
)

// installWithPlan mirrors the plan-then-install sequence of reconcileInstall,
// pointing Nelm at the envtest API server instead of the in-cluster one.
func installWithPlan(r *ReleaseReconciler, rel *nelmv1alpha1.Release, chartPath string, resolved *values.ResolvedValues) error {
	ctx := logboek.NewContext(ctx, logboek.DefaultLogger())
	kubeOpts := common.KubeConnectionOptions{KubeConfigBase64: envtestKubeConfigBase64()}

	planOpts, err := r.buildPlanInstallOptions(rel, chartPath, GinkgoT().TempDir(), resolved)
	Expect(err).NotTo(HaveOccurred())
	planOpts.KubeConnectionOptions = kubeOpts

	planArtifact, err := action.ReleasePlanInstall(ctx, rel.Name, rel.GetReleaseNamespace(), planOpts)
	Expect(err).To(Or(MatchError(action.ErrResourceChangesPlanned), MatchError(action.ErrReleaseInstallPlanned)))

	installOpts, err := r.buildInstallOptions(rel, chartPath, GinkgoT().TempDir(), resolved)
	Expect(err).NotTo(HaveOccurred())
	installOpts.KubeConnectionOptions = kubeOpts
	installOpts.LegacyPlanArtifact = planArtifact
	installOpts.PlanArtifactLifetime = 10 * time.Minute

	_, err = action.ReleaseInstall(ctx, rel.Name, rel.GetReleaseNamespace(), installOpts)

	return err
}

func envtestKubeConfigBase64() string {
	kubeConfig := clientcmdapi.NewConfig()
	kubeConfig.Clusters["envtest"] = &clientcmdapi.Cluster{Server: cfg.Host, CertificateAuthorityData: cfg.CAData}
	kubeConfig.AuthInfos["envtest"] = &clientcmdapi.AuthInfo{ClientCertificateData: cfg.CertData, ClientKeyData: cfg.KeyData}
	kubeConfig.Contexts["envtest"] = &clientcmdapi.Context{Cluster: "envtest", AuthInfo: "envtest"}
	kubeConfig.CurrentContext = "envtest"

	data, err := clientcmd.Write(*kubeConfig)
	Expect(err).NotTo(HaveOccurred())

	return base64.StdEncoding.EncodeToString(data)
}

func createTestNamespace() string {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "release-install-"}}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, ns))).To(Succeed())
	})

	return ns.Name
}

func writeChart(dir, template string) string {
	chartPath := filepath.Join(dir, "chart")
	Expect(os.MkdirAll(filepath.Join(chartPath, "templates"), 0o755)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(chartPath, "Chart.yaml"), []byte("apiVersion: v2\nname: test\nversion: 0.1.0\n"), 0o644)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(chartPath, "templates", "resource.yaml"), []byte(template), 0o644)).To(Succeed())

	return chartPath
}

const configMapTemplate = `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}
data:
  rev: {{ .Values.rev | quote }}
`

// Nothing runs the Deployment controller in envtest, so this Deployment never
// becomes ready.
const deploymentTemplate = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .Release.Name }}
spec:
  selector:
    matchLabels:
      app: {{ .Release.Name }}
  template:
    metadata:
      labels:
        app: {{ .Release.Name }}
    spec:
      containers:
        - name: app
          image: registry.example.com/app:1
`

var _ = Describe("Release install through a plan", func() {
	It("keeps 10 revisions when spec.releaseStorage is not set", func() {
		dir := GinkgoT().TempDir()
		chartPath := writeChart(dir, configMapTemplate)

		r := &ReleaseReconciler{}
		rel := &nelmv1alpha1.Release{
			ObjectMeta: metav1.ObjectMeta{Name: "history", Namespace: createTestNamespace()},
		}

		for i := 1; i <= common.DefaultReleaseHistoryLimit+2; i++ {
			valuesFile := filepath.Join(dir, fmt.Sprintf("values-%d.yaml", i))
			Expect(os.WriteFile(valuesFile, fmt.Appendf(nil, "rev: %d\n", i), 0o644)).To(Succeed())

			Expect(installWithPlan(r, rel, chartPath, &values.ResolvedValues{ValuesFiles: []string{valuesFile}})).To(Succeed())
		}

		var secrets corev1.SecretList
		Expect(k8sClient.List(ctx, &secrets, client.InNamespace(rel.Namespace),
			client.MatchingLabels{"owner": "helm", "name": rel.Name})).To(Succeed())
		Expect(secrets.Items).To(HaveLen(common.DefaultReleaseHistoryLimit))
	})

	DescribeTable("waits for an unready Deployment on install",
		func(finalTracking bool, matchErr OmegaMatcher) {
			chartPath := writeChart(GinkgoT().TempDir(), deploymentTemplate)

			r := &ReleaseReconciler{}
			rel := &nelmv1alpha1.Release{
				ObjectMeta: metav1.ObjectMeta{Name: "final-tracking", Namespace: createTestNamespace()},
				Spec: nelmv1alpha1.ReleaseSpec{
					Tracking: &nelmv1alpha1.TrackingConfig{
						// Fails the spec fast instead of hanging if Nelm waits for the Deployment.
						ReadinessTimeout: metav1.Duration{Duration: 5 * time.Second},
						FinalTracking:    finalTracking,
					},
				},
			}

			Expect(installWithPlan(r, rel, chartPath, &values.ResolvedValues{})).To(matchErr)
		},
		Entry("never when finalTracking is unset", false, Succeed()),
		Entry("until the readiness deadline when finalTracking is true", true,
			MatchError(And(ContainSubstring("track resource readiness"), ContainSubstring("context deadline exceeded")))),
	)

	It("fails without panicking when a hook-failed hook's tracking is skipped", func() {
		chartPath := writeChart(GinkgoT().TempDir(), deploymentTemplate)
		// The post-install hook keeps the Deployment's readiness tracked, so the
		// install fails and Nelm builds a failure plan for the hook-failed hook
		// whose own readiness tracking was skipped.
		Expect(os.WriteFile(filepath.Join(chartPath, "templates", "hook.yaml"), []byte(`apiVersion: batch/v1
kind: Job
metadata:
  name: hook
  annotations:
    helm.sh/hook: post-install
    helm.sh/hook-delete-policy: hook-failed
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: app
          image: registry.example.com/app:1
`), 0o644)).To(Succeed())

		r := &ReleaseReconciler{}
		rel := &nelmv1alpha1.Release{
			ObjectMeta: metav1.ObjectMeta{Name: "hook-failed", Namespace: createTestNamespace()},
			Spec: nelmv1alpha1.ReleaseSpec{
				Tracking: &nelmv1alpha1.TrackingConfig{ReadinessTimeout: metav1.Duration{Duration: 5 * time.Second}},
			},
		}

		Expect(installWithPlan(r, rel, chartPath, &values.ResolvedValues{})).To(
			MatchError(ContainSubstring("track resource readiness")))
	})
})
