// Package config loads the Ring Promoter configuration from a YAML file and
// applies environment-variable overrides. The application registry lives in the
// file (mounted from a ConfigMap in k3s) so that adding an application needs no
// code change; secrets and per-environment knobs come from the environment.
package config

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/ring"
	"gopkg.in/yaml.v3"
)

// Deployer / Health / Store selector values.
const (
	DeployerKubectl = "kubectl"
	DeployerLog     = "log"
	// DeployerGitHub triggers an existing GitHub Actions workflow (for apps
	// deployed to VMs by their own CI/CD, e.g. wslproxy) rather than talking
	// to Kubernetes. It requires a per-app `github:` block.
	DeployerGitHub = "github"
	// DeployerK8sJob runs each deploy as a Kubernetes Job executing the app's
	// deployment script (see internal/executor/k8sjob). It requires a per-app
	// `k8sjob:` block.
	DeployerK8sJob = "k8sjob"

	HealthHTTP   = "http"
	HealthAlways = "always"

	StorePostgres = "postgres"
	StoreMemory   = "memory"
)

// Defaults applied when a value is not set.
const (
	defaultRetryCount = 3
	defaultRetryDelay = 5 * time.Second
	defaultOpTimeout  = 10 * time.Minute
)

// Config is the fully-resolved runtime configuration.
type Config struct {
	// ListenAddr is the HTTP bind address, e.g. ":8080".
	ListenAddr string `yaml:"listen_addr"`
	// APIToken guards every /api route (bearer token). Prefer setting this via
	// the RP_API_TOKEN environment variable / Secret rather than the file.
	APIToken string `yaml:"api_token"`
	// ProdPassword, when set, is additionally required for any operation that
	// deploys to the LAST ring (production): promoting into it, seeding it
	// directly, or enabling auto-promote into it. Rollbacks are exempt so
	// incident response is never slowed down. Empty = no extra protection.
	// Prefer the RP_PROD_PASSWORD environment variable / Secret over the file.
	ProdPassword string `yaml:"production_password"`

	// Deployer selects the deploy backend: "kubectl" or "log".
	Deployer string `yaml:"deployer"`
	// Health selects the health backend: "http" or "always".
	Health string `yaml:"health"`

	// OperationTimeout bounds a single seed/promote/rollback end-to-end
	// (deploy + rollout wait + health retries + any auto-rollback). The
	// operation runs detached from the HTTP request, so a client disconnect or
	// load-balancer idle-timeout cannot abort an in-flight deploy or rollback.
	OperationTimeout Duration `yaml:"operation_timeout"`

	Retry RetryConfig `yaml:"retry"`
	// GoAround retries failed deploys for every app (see go_around.go);
	// apps[].go_around overrides it per app.
	GoAround *GoAroundConfig `yaml:"go_around"`
	Database DatabaseConfig  `yaml:"database"`
	Ollama   OllamaConfig    `yaml:"ollama"`
	Claude   ClaudeConfig    `yaml:"claude"`
	// OpsAPILogin lets people sign in with their OpsAPI account instead of the
	// shared API token (see opsapi_login.go).
	OpsAPILogin OpsAPILoginConfig `yaml:"opsapi_login"`
	// QAAgent registers an optional external QA agent that reports workflow
	// go/no-go and environment health. Nil / absent = integration off.
	QAAgent *QAAgentConfig `yaml:"qa_agent"`
	Apps    []AppConfig    `yaml:"apps"`
	// Pipelines are multi-app release workflows (see PipelineConfig).
	Pipelines []PipelineConfig `yaml:"pipelines"`
	// SecurityPolicy is the default AppSec policy for every app without its
	// own promotion_policy.security (see SecurityPolicy). Nil = none.
	SecurityPolicy *SecurityPolicy `yaml:"security_policy"`
	// Observability configures the built-in ring prober (uptime, latency
	// baseline, error budgets).
	Observability ObservabilityConfig `yaml:"observability"`
	// AI declares the LLM providers and agents that staff the checkpoints.
	AI AIConfig `yaml:"ai"`
	// Missions holds the global settings for standing goals (see missions.go).
	Missions MissionsConfig `yaml:"missions"`
	// SecretScanning, when set, scans every app with a source_repo for
	// leaked credentials (apps may override or disable it).
	SecretScanning *SecretScanConfig `yaml:"secret_scanning"`
}

// OllamaConfig configures the optional AI failure-diagnosis feature: when a
// seed/promote/rollback fails, the UI can ask an Ollama server to explain why
// in simple language. The feature is enabled only when both URL and JWTSecret
// are set; otherwise the diagnose endpoint reports it as unavailable.
type OllamaConfig struct {
	// URL is the Ollama server base URL, e.g. "https://ollama.workstation.co.uk".
	URL string `yaml:"url"`
	// Model is the Ollama model used for diagnosis. Default "qwen3-coder:30b".
	Model string `yaml:"model"`
	// JWTSecret signs the per-request HS256 JWT sent in the x-api-key header
	// (the auth gateway in front of Ollama verifies it). Prefer setting this
	// via the RP_OLLAMA_JWT_SECRET environment variable / Secret over the file.
	JWTSecret string `yaml:"jwt_secret"`
}

// Enabled reports whether AI diagnosis is fully configured.
func (o OllamaConfig) Enabled() bool { return o.URL != "" && o.JWTSecret != "" }

// ClaudeConfig configures the Claude API as the AI provider for failure
// diagnosis and test plans. When an API key is set it takes precedence over
// Ollama; otherwise the Ollama settings apply.
type ClaudeConfig struct {
	// APIKey authenticates to the Claude API. Prefer setting this via the
	// RP_CLAUDE_API_KEY environment variable / Secret over the file.
	APIKey string `yaml:"api_key"`
	// Model is the Claude model id. Default "claude-opus-5-5".
	Model string `yaml:"model"`
}

// Enabled reports whether the Claude provider is configured.
func (c ClaudeConfig) Enabled() bool { return c.APIKey != "" }

// RetryConfig controls the post-deploy health-check retry loop.
//
// Count and Delay are pointers so that an explicit 0 (e.g. `count: 0`, meaning
// "one health check, no retries before rollback") is honored and not confused
// with an unset value that should receive the default.
type RetryConfig struct {
	// Count is the number of additional attempts after the first check.
	// nil = unset (defaulted); 0 = exactly one check, no retries.
	Count *int `yaml:"count"`
	// Delay is the wait between attempts. nil = unset (defaulted).
	Delay *Duration `yaml:"delay"`
}

// RetryCount returns the resolved retry count (default if unset).
func (r RetryConfig) RetryCount() int {
	if r.Count != nil {
		return *r.Count
	}
	return defaultRetryCount
}

// RetryDelay returns the resolved delay between attempts (default if unset).
func (r RetryConfig) RetryDelay() time.Duration {
	if r.Delay != nil {
		return r.Delay.Std()
	}
	return defaultRetryDelay
}

// DatabaseConfig selects and configures the persistence backend.
type DatabaseConfig struct {
	// Driver is "postgres" or "memory".
	Driver string `yaml:"driver"`
	// DSN is the Postgres connection string (ignored for the memory driver).
	DSN string `yaml:"dsn"`
}

// AppConfig defines one managed application and how it is deployed / checked in
// each ring.
type AppConfig struct {
	Name string `yaml:"name"`
	// DependsOn lists applications this app depends on. It supplies the
	// configuration-owned edges in the dashboard topology.
	DependsOn []string `yaml:"depends_on"`
	// DisplayName is the human-friendly title the UI shows for this app (e.g.
	// "diytaxreturn proxy"). Optional; empty means "show the name". Only a
	// label: API paths, stored ring state and history keep using Name, so
	// changing the display name never orphans data.
	DisplayName string `yaml:"display_name"`
	// Deployer selects the deploy mechanism for THIS app, overriding the global
	// `deployer`. One of "kubectl", "log" or "github". Empty means "use the
	// global deployer". This lets one control plane manage Kubernetes apps and
	// VM/CI-deployed apps (e.g. wslproxy) side by side.
	Deployer string `yaml:"deployer"`
	// GitHub configures the CI-dispatch deployer; required when Deployer is
	// "github", ignored otherwise.
	GitHub *GitHubDeployConfig `yaml:"github"`
	// K8sJob configures the Kubernetes Job deployer; required when Deployer is
	// "k8sjob", ignored otherwise.
	K8sJob *K8sJobConfig `yaml:"k8sjob"`
	// PromotionPolicy adds gates (maintenance windows, QA/release sign-off, a
	// valid change-request code) that must be satisfied before a version may be
	// deployed into a sensitive ring. Optional; nil means no extra gating.
	PromotionPolicy *PromotionPolicy `yaml:"promotion_policy"`
	// Location is the geographic home of this application (where it actually
	// runs). Optional: existing configs without it keep working, and the Rings
	// globe then parks the body on a latency orbit instead of a map pin.
	Location *AppLocation `yaml:"location"`
	// Links are places an operator goes to test this app once a version is
	// deployed (web UI, TestFlight, API docs, a dashboard). They apply to
	// every ring; URL placeholders make them ring-specific (see LinkConfig).
	Links []LinkConfig `yaml:"links"`
	// Rings maps a ring name (see package ring) to its deploy target.
	Rings map[string]RingConfig `yaml:"rings"`
	// SourceRepo is the http(s) URL of the app's source repository — DevOps
	// level 1 (save every change). Optional: github-deployed apps infer it.
	SourceRepo string `yaml:"source_repo"`
	// IaC records the infrastructure-as-code behind the rings — DevOps level 4.
	IaC *IaCConfig `yaml:"iac"`
	// SLO is the reliability target the error budget is measured against —
	// DevOps level 7. With enforce: true an exhausted budget is a promotion
	// checkpoint.
	SLO *SLOConfig `yaml:"slo"`
	// FlightMode is pilot, copilot or autopilot (see config.FlightModes):
	// how much of a promotion the AI crew decides. Empty = ai.default_flight_mode.
	FlightMode string `yaml:"flight_mode"`
	// Missions are standing goals the AI crew works toward (see missions.go).
	Missions []MissionConfig `yaml:"missions"`

	// GoAround overrides the global go_around policy for this app: how many
	// times a failed deploy is tried again, and whether the AI crew helps.
	GoAround *GoAroundConfig `yaml:"go_around"`
	// RolloutTimeout bounds how long the kubectl deployer waits for this
	// app's rollout to become available (kubectl rollout status). Empty =
	// 2m. Raise it for services that start slowly or roll several replicas
	// one at a time (a JVM service behind a startup probe, for example);
	// it must fit inside operation_timeout.
	RolloutTimeout Duration `yaml:"rollout_timeout"`
	// SecretScanning picks the secrets scanner for this app (builtin, github
	// or gitlab); it overrides the top-level setting.
	SecretScanning *SecretScanConfig `yaml:"secret_scanning"`
}

// LinkConfig is one test link shown on a ring after a deploy. URL may use the
// placeholders {app}, {ring}, {target_env} and {version} (path-escaped), e.g.
// "https://{ring}.example.com/" or "https://github.com/o/r/releases/tag/{version}".
type LinkConfig struct {
	Label string `yaml:"label"`
	URL   string `yaml:"url"`
	// Kind picks the icon and grouping: web (default), ios, android, api,
	// docs, dashboard, release, artifact, ci or other.
	Kind string `yaml:"kind"`
}

// LinkKinds are the accepted LinkConfig kinds.
var LinkKinds = []string{"web", "ios", "android", "api", "docs", "dashboard", "release", "artifact", "ci", "other"}

// Render resolves the URL placeholders for one deployed version.
func (l LinkConfig) Render(app, ringName, targetEnv, version string) string {
	return strings.NewReplacer(
		"{app}", url.PathEscape(app),
		"{ring}", url.PathEscape(ringName),
		"{target_env}", url.PathEscape(targetEnv),
		"{version}", url.PathEscape(version),
	).Replace(l.URL)
}

// KindOrDefault returns Kind, defaulting to "web".
func (l LinkConfig) KindOrDefault() string {
	if l.Kind == "" {
		return "web"
	}
	return l.Kind
}

func validateLinks(where string, links []LinkConfig) error {
	for i, l := range links {
		if strings.TrimSpace(l.Label) == "" {
			return fmt.Errorf("%s link %d has no label", where, i+1)
		}
		u, err := url.Parse(l.Render("app", "ring", "env", "v1"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s link %q has invalid url %q (want an absolute http(s) URL)", where, l.Label, l.URL)
		}
		if !slices.Contains(LinkKinds, l.KindOrDefault()) {
			return fmt.Errorf("%s link %q has unknown kind %q (want one of %s)", where, l.Label, l.Kind, strings.Join(LinkKinds, ", "))
		}
	}
	return nil
}

// AppLocation is a geographic pin for an application. Lat/lng place it on the
// Rings globe; city/region are labels the UI shows next to TTFB.
type AppLocation struct {
	// Lat is WGS84 latitude in degrees (−90…90).
	Lat float64 `yaml:"lat" json:"lat"`
	// Lng is WGS84 longitude in degrees (−180…180).
	Lng float64 `yaml:"lng" json:"lng"`
	// City is a human label (e.g. "London"). Optional.
	City string `yaml:"city" json:"city,omitempty"`
	// Region is a country/region code or name (e.g. "GB", "eu-west-2"). Optional.
	Region string `yaml:"region" json:"region,omitempty"`
}

// GitHubDeployConfig configures the "github" deployer for one application: it
// triggers a workflow-dispatch on the app's own CI/CD pipeline. The API token
// itself is NOT stored here — it comes from the environment variable named by
// TokenEnv (populated from a Secret).
type GitHubDeployConfig struct {
	// Owner and Repo identify the repository hosting the workflow.
	Owner string `yaml:"owner"`
	Repo  string `yaml:"repo"`
	// Workflow is the workflow file name or numeric id to dispatch.
	Workflow string `yaml:"workflow"`
	// Ref is the git ref the workflow runs FROM (branch/tag). Default "build".
	Ref string `yaml:"ref"`
	// VersionAsRef dispatches the workflow ON the deployed version's git ref
	// instead of Ref. For workflows with no version input that build whatever
	// ref they run from (e.g. ios_release.yml: dispatch on a v* tag releases
	// that tag, on main releases main). The workflow file must exist on every
	// deployable ref.
	VersionAsRef bool `yaml:"version_as_ref"`
	// DeployMode is the value sent as the mode input. Default "full".
	DeployMode string `yaml:"deploy_mode"`
	// Input-name overrides for the dispatch payload. They default to the
	// wslproxy deploy-single-environment.yml schema (ENV / DEPLOY_BRANCH /
	// DEPLOY_MODE) but are configurable for other workflows. Set any of them to
	// "-" to OMIT that input entirely — required for workflows that do not
	// declare it (GitHub 422s on undeclared inputs), e.g. spectoncr's
	// deploy-spectoncr.yml has no version or mode input. NOTE: leaving a name
	// blank does NOT omit — a blank name falls back to its default (ENV /
	// DEPLOY_BRANCH / DEPLOY_MODE) and is still sent; only "-" omits.
	EnvInput     string `yaml:"env_input"`
	VersionInput string `yaml:"version_input"`
	ModeInput    string `yaml:"mode_input"`
	// ExtraInputs are additional static dispatch inputs sent verbatim.
	ExtraInputs map[string]string `yaml:"extra_inputs"`
	// TokenEnv names the environment variable holding the API token. Default
	// "RP_GITHUB_TOKEN".
	TokenEnv string `yaml:"token_env"`
	// APIBaseURL overrides the GitHub API base (e.g. for GitHub Enterprise).
	APIBaseURL string `yaml:"api_base_url"`
	// PollInterval is how often the dispatched run is polled. Default 15s.
	PollInterval *Duration `yaml:"poll_interval"`
	// RunLookupTimeout bounds how long to wait for the dispatched run to appear.
	// Default 60s.
	RunLookupTimeout *Duration `yaml:"run_lookup_timeout"`
	// VerifyVersion controls whether the promoted version is validated as a git
	// ref of Owner/Repo before anything is dispatched. Default true.
	//
	// Set false when the version is NOT a ref of the workflow's repository —
	// the workflow deploys an artifact identified some other way. The
	// diytaxreturn-opsapi app is the case this exists for: its workflow
	// (deploy-lapis.yml) lives in diy-tax-return-uk, but the version promoted
	// through its rings is a docker image tag built from the SEPARATE
	// bwalia/opsapi repo. Validating it against diy-tax-return-uk rejected
	// every seed with "version not found in source repository".
	//
	// Disabling this also stops the version DROPDOWN from offering that repo's
	// branches and tags — which for such an app were never deployable anyway —
	// so the UI falls back to free-form input. It does not weaken the deploy:
	// the workflow still has to find the artifact, and deploy-lapis.yml checks
	// the tag exists on Docker Hub before it touches helm.
	VerifyVersion *bool `yaml:"verify_version"`
}

// VerifiesVersion reports whether the promoted version should be validated as a
// git ref of the workflow's repository. Defaults to true when unset.
func (g *GitHubDeployConfig) VerifiesVersion() bool {
	if g == nil || g.VerifyVersion == nil {
		return true
	}
	return *g.VerifyVersion
}

// K8sJobConfig configures the "k8sjob" deployer for one application: each
// seed/promote/rollback runs as a Kubernetes Job whose container executes the
// app's deployment script. Ring Promoter injects the runner contract as
// environment variables (RP_APP, RP_RING, RP_VERSION, RP_TARGET_ENV,
// RP_EXECUTION_ID); the script signals the outcome through its exit code and
// its stdout/stderr become the live deploy log.
type K8sJobConfig struct {
	// Namespace the Jobs run in. Default "ring-exec".
	Namespace string `yaml:"namespace"`
	// Image is the runner image containing the deployment script. Required.
	// Pin a version (no :latest) — a runner change should ship like any other
	// version change.
	Image string `yaml:"image"`
	// Command and Args override the image's entrypoint, e.g.
	// command: ["/scripts/deploy.sh"].
	Command []string `yaml:"command"`
	Args    []string `yaml:"args"`
	// RestartArgs, when set, enables POST .../rings/{ring}/restart for this
	// app: the restart runs as a Job exactly like a deploy (same image, service
	// account, env, resources, timeout, ttl) but with these args, plus
	// RP_ACTION=restart and RP_RESTART_DEPLOYMENTS (space-separated names, ""
	// = the script's default set). RP_VERSION is the ring's current version.
	// Unset = restart unsupported (409). RestartCommand overrides Command for
	// the restart Job; default Command.
	RestartCommand []string `yaml:"restart_command"`
	RestartArgs    []string `yaml:"restart_args"`
	// Env are additional environment variables, merged with the injected RP_*
	// contract variables (the contract wins on a name clash).
	Env map[string]string `yaml:"env"`
	// EnvFromSecrets / EnvFromConfigMaps expose whole Secrets/ConfigMaps (in
	// the Job's namespace) to the container as environment. Secret VALUES
	// never appear in this file — only names.
	EnvFromSecrets    []string `yaml:"env_from_secrets"`
	EnvFromConfigMaps []string `yaml:"env_from_config_maps"`
	// ImagePullSecrets name the registry credentials for pulling Image.
	ImagePullSecrets []string `yaml:"image_pull_secrets"`
	// ServiceAccount the Job pods run as. Empty = the namespace's default
	// ServiceAccount; set "ring-deploy-job" (see deploy/k8s/rbac.yaml) when
	// the script needs to talk to the cluster.
	ServiceAccount string          `yaml:"service_account"`
	Resources      K8sJobResources `yaml:"resources"`
	// Timeout bounds one Job end-to-end (activeDeadlineSeconds). Default 30m.
	Timeout *Duration `yaml:"timeout"`
	// Retries is the Job's backoffLimit: extra attempts after a failed one,
	// each in a fresh pod. Default 0.
	Retries *int `yaml:"retries"`
	// TTLAfterFinished keeps the finished Job (and its logs) inspectable
	// before Kubernetes garbage-collects it. Default 1h.
	TTLAfterFinished *Duration         `yaml:"ttl_after_finished"`
	NodeSelector     map[string]string `yaml:"node_selector"`
	// HostNetwork puts the Job on the node's network. Use it when CNI
	// overlay egress cannot reach GitHub (connection reset / TLS timeout)
	// but the node itself can. Pairs with dnsPolicy ClusterFirstWithHostNet.
	HostNetwork bool               `yaml:"host_network"`
	Tolerations []K8sJobToleration `yaml:"tolerations"`
	// SecurityContext, when set, is applied to the Job container. Leave it unset
	// for ordinary deploy scripts (kubectl/helm) — they need no elevation. Set
	// `privileged: true` only for a runner that builds container images
	// in-cluster (e.g. BuildKit): the daemon needs it. Scope such a runner to a
	// single app and a dedicated ServiceAccount.
	SecurityContext *K8sJobSecurityContext `yaml:"security_context"`
	// Affinity is a raw Kubernetes affinity object passed through verbatim.
	Affinity    map[string]any    `yaml:"affinity"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
	// PollInterval is how often the Job's status is polled. Default 3s.
	PollInterval *Duration `yaml:"poll_interval"`
}

// K8sJobResources are the Job container's compute requests/limits, as
// Kubernetes quantity strings (e.g. "250m", "512Mi").
type K8sJobResources struct {
	CPURequest    string `yaml:"cpu_request"`
	MemoryRequest string `yaml:"memory_request"`
	CPULimit      string `yaml:"cpu_limit"`
	MemoryLimit   string `yaml:"memory_limit"`
}

// K8sJobToleration mirrors a Kubernetes toleration.
type K8sJobToleration struct {
	Key      string `yaml:"key"`
	Operator string `yaml:"operator"`
	Value    string `yaml:"value"`
	Effect   string `yaml:"effect"`
}

// K8sJobSecurityContext is the subset of a container securityContext an app may
// request for its deploy Job. Pointer fields keep an explicit false/0 distinct
// from unset. Only image-building runners should need `privileged`.
type K8sJobSecurityContext struct {
	Privileged             *bool  `yaml:"privileged"`
	RunAsUser              *int64 `yaml:"run_as_user"`
	RunAsGroup             *int64 `yaml:"run_as_group"`
	RunAsNonRoot           *bool  `yaml:"run_as_non_root"`
	ReadOnlyRootFilesystem *bool  `yaml:"read_only_root_filesystem"`
}

// RestartEnabled reports whether this app configured a restart task.
func (k *K8sJobConfig) RestartEnabled() bool { return len(k.RestartArgs) > 0 }

// ResolvedRestartCommand is the restart Job's command: restart_command, else
// the deploy command.
func (k *K8sJobConfig) ResolvedRestartCommand() []string {
	if len(k.RestartCommand) > 0 {
		return k.RestartCommand
	}
	return k.Command
}

// Defaults applied to an unset k8sjob field.
const (
	defaultK8sJobNamespace = "ring-exec"
	defaultK8sJobTimeout   = 30 * time.Minute
	defaultK8sJobTTL       = time.Hour
	defaultK8sJobPoll      = 3 * time.Second
)

// ResolvedNamespace returns the namespace (default if unset).
func (k *K8sJobConfig) ResolvedNamespace() string {
	if k.Namespace != "" {
		return k.Namespace
	}
	return defaultK8sJobNamespace
}

// ResolvedTimeout returns the job timeout (default if unset).
func (k *K8sJobConfig) ResolvedTimeout() time.Duration {
	if k.Timeout != nil {
		return k.Timeout.Std()
	}
	return defaultK8sJobTimeout
}

// ResolvedRetries returns the backoffLimit (default 0; explicit 0 honored).
func (k *K8sJobConfig) ResolvedRetries() int {
	if k.Retries != nil {
		return *k.Retries
	}
	return 0
}

// ResolvedTTL returns the finished-Job retention (default if unset).
func (k *K8sJobConfig) ResolvedTTL() time.Duration {
	if k.TTLAfterFinished != nil {
		return k.TTLAfterFinished.Std()
	}
	return defaultK8sJobTTL
}

// ResolvedPollInterval returns the status poll cadence (default if unset).
func (k *K8sJobConfig) ResolvedPollInterval() time.Duration {
	if k.PollInterval != nil {
		return k.PollInterval.Std()
	}
	return defaultK8sJobPoll
}

// RingConfig describes how to deploy and health-check one application in one
// ring.
type RingConfig struct {
	// Namespace is the k8s namespace hosting this ring.
	Namespace string `yaml:"namespace"`
	// Deployment is the name of the k8s Deployment to update.
	Deployment string `yaml:"deployment"`
	// Container is the container within the Deployment whose image is set.
	Container string `yaml:"container"`
	// Image is the image repository (without tag); the tag is the version.
	Image string `yaml:"image"`
	// HealthURL is the URL whose response is checked for ring health.
	HealthURL string `yaml:"health_url"`
	// HealthExpectStatus, when non-zero, is the exact HTTP status code that
	// means healthy for this ring — instead of the default "any 2xx". Use it
	// for endpoints whose healthy response is not 2xx: e.g. spectoncr's auth-
	// gated registry returns 401 on GET /v2/ when it is up (that 401 is exactly
	// the signal deploy-spectoncr.yml itself asserts as healthy), so its rings
	// set health_expect_status: 401.
	HealthExpectStatus int `yaml:"health_expect_status"`
	// HealthVersionField, when set, names the JSON field in the health response
	// body that reports the RUNNING version (dotted path for nested fields,
	// e.g. "version" or "build.version"). Post-deploy health checks then also
	// require the reported version to equal the version just deployed — so an
	// old version still answering "200 OK" no longer passes as a successful
	// deployment. The app must report the exact version string being deployed
	// (the image tag for kubectl apps, the branch/ref for CI-deployed apps).
	// Mutually exclusive with HealthVersionHeader.
	HealthVersionField string `yaml:"health_version_field"`
	// HealthVersionHeader names a response header carrying the running version
	// (e.g. "X-App-Version"), as an alternative to HealthVersionField.
	HealthVersionHeader string `yaml:"health_version_header"`
	// TargetEnv is the environment name a non-Kubernetes deployer ships this
	// ring to (e.g. "int", "test", "prod"). Required for the "github" deployer;
	// ignored by the kubectl deployer.
	TargetEnv string `yaml:"target_env"`
	// Deployer overrides the app's deployer for THIS ring only ("github",
	// "k8sjob", "kubectl" or "log"; empty = the app's). It lets one app move
	// rings to a new mechanism one at a time — e.g. int on k8sjob while prod
	// stays on github until int has proven it. The app must carry the config
	// block every deployer it uses needs (a `github` and/or `k8sjob` block).
	Deployer string `yaml:"deployer"`
	// Ref pins the version (git branch/tag/sha) this ring always deploys,
	// overriding the seeded/promoted version. Use it when a ring is fixed to a
	// source branch — e.g. acceptance may only ever run `release`: setting
	// `ref: release` makes both seed and promote to that ring ship `release`,
	// so "promote to acc" deploys release while int/test carry main.
	// A pinned ring that also sets HealthVersionField/Header records, after a
	// healthy deploy, the version its endpoint REPORTS running (e.g. v1.0.36)
	// instead of the literal ref name — the pin controls what is dispatched,
	// the endpoint tells us what actually shipped.
	// Only meaningful for branch/CI-based deployers (github); leave empty
	// otherwise (the kubectl deployer treats the version as an image tag).
	Ref string `yaml:"ref"`
	// AutoPromote, when set, makes config the OWNER of this ring's auto-promote
	// switch: the value is reconciled onto stored state at start-up, and the
	// API's toggle refuses to change it (409). Leave it UNSET to keep the
	// historical behaviour — auto-promote is then runtime-only state, off by
	// default, flipped through the API/UI and never touched by config.
	//
	// Absent, true and false are three distinct states, hence the pointer: a
	// plain bool would make every existing config silently claim ownership of
	// every ring and switch auto-promote off wherever an operator had turned it
	// on.
	//
	// Enabling auto-promote INTO the production ring is refused here (see
	// Validate) — that path is guarded by RP_PROD_PASSWORD at the API, and
	// config must not become a way around it.
	AutoPromote *bool `yaml:"auto_promote"`
	// Links are test links for this ring only, shown after the app-level ones
	// (see AppConfig.Links).
	Links []LinkConfig `yaml:"links"`
}

// AutoPromoteOwnedByConfig reports whether config declares this ring's
// auto-promote setting, making it authoritative over stored state.
func (r RingConfig) AutoPromoteOwnedByConfig() bool { return r.AutoPromote != nil }

// Duration is a time.Duration that unmarshals from a YAML string like "5s".
type Duration time.Duration

// UnmarshalYAML parses a Go duration string, plus a whole number of days
// ("30d") — the unit SLO windows are naturally written in.
func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n >= 0 {
			*d = Duration(time.Duration(n) * 24 * time.Hour)
			return nil
		}
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Std returns the value as a time.Duration.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// App returns the configuration for the named application.
func (c *Config) App(name string) (AppConfig, bool) {
	for _, a := range c.Apps {
		if a.Name == name {
			return a, true
		}
	}
	return AppConfig{}, false
}

// Load reads the YAML file at path (if non-empty), applies environment
// overrides, fills defaults, and validates the result.
func Load(path string) (*Config, error) {
	cfg := &Config{}

	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config %q: %w", path, err)
		}
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("parse config %q: %w", path, err)
		}
	}

	cfg.applyEnv()
	cfg.applyDefaults()

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// applyEnv overrides file values with environment variables when set.
func (c *Config) applyEnv() {
	if v := os.Getenv("RP_LISTEN_ADDR"); v != "" {
		c.ListenAddr = v
	}
	if v := os.Getenv("RP_API_TOKEN"); v != "" {
		c.APIToken = v
	}
	if v := os.Getenv("RP_PROD_PASSWORD"); v != "" {
		c.ProdPassword = v
	}
	c.OpsAPILogin.applyEnv()
	if v := os.Getenv("RP_DEPLOYER"); v != "" {
		c.Deployer = v
	}
	if v := os.Getenv("RP_HEALTH"); v != "" {
		c.Health = v
	}
	if v := os.Getenv("RP_OLLAMA_URL"); v != "" {
		c.Ollama.URL = v
	}
	if v := os.Getenv("RP_OLLAMA_MODEL"); v != "" {
		c.Ollama.Model = v
	}
	if v := os.Getenv("RP_OLLAMA_JWT_SECRET"); v != "" {
		c.Ollama.JWTSecret = v
	}
	if v := os.Getenv("RP_CLAUDE_API_KEY"); v != "" {
		c.Claude.APIKey = v
	}
	if v := os.Getenv("RP_CLAUDE_MODEL"); v != "" {
		c.Claude.Model = v
	}
	if v := os.Getenv("RP_QA_AGENT_URL"); v != "" {
		if c.QAAgent == nil {
			c.QAAgent = &QAAgentConfig{}
		}
		c.QAAgent.URL = v
	}
	if v := os.Getenv("RP_QA_AGENT_NAME"); v != "" {
		if c.QAAgent == nil {
			c.QAAgent = &QAAgentConfig{}
		}
		c.QAAgent.Name = v
	}
	if v := os.Getenv("RP_DB_DRIVER"); v != "" {
		c.Database.Driver = v
	}
	if v := os.Getenv("RP_DB_DSN"); v != "" {
		c.Database.DSN = v
	}
	if v := os.Getenv("RP_RETRY_COUNT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Retry.Count = &n
		}
	}
	if v := os.Getenv("RP_RETRY_DELAY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			dd := Duration(d)
			c.Retry.Delay = &dd
		}
	}
	if v := os.Getenv("RP_OP_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			c.OperationTimeout = Duration(d)
		}
	}
}

// applyDefaults fills unset fields with sensible local-development defaults.
func (c *Config) applyDefaults() {
	if c.ListenAddr == "" {
		c.ListenAddr = ":8080"
	}
	if c.Deployer == "" {
		c.Deployer = DeployerLog
	}
	if c.Health == "" {
		c.Health = HealthAlways
	}
	if c.Database.Driver == "" {
		c.Database.Driver = StoreMemory
	}
	if c.Retry.Count == nil {
		n := defaultRetryCount
		c.Retry.Count = &n
	}
	if c.Retry.Delay == nil {
		d := Duration(defaultRetryDelay)
		c.Retry.Delay = &d
	}
	if c.OperationTimeout == 0 {
		c.OperationTimeout = Duration(defaultOpTimeout)
	}
	c.OpsAPILogin.applyDefaults()
	if c.Ollama.Model == "" {
		c.Ollama.Model = "qwen3-coder:30b"
	}
	if c.Claude.Model == "" {
		c.Claude.Model = "claude-opus-5-5"
	}
}

// Validate checks the configuration for obvious mistakes.
func (c *Config) Validate() error {
	if c.APIToken == "" {
		return fmt.Errorf("api token is required (set RP_API_TOKEN or api_token)")
	}
	if err := c.OpsAPILogin.validate(); err != nil {
		return err
	}
	switch c.Deployer {
	case DeployerKubectl, DeployerLog, DeployerGitHub, DeployerK8sJob:
	default:
		return fmt.Errorf("unknown deployer %q (want %q, %q, %q or %q)", c.Deployer, DeployerKubectl, DeployerLog, DeployerGitHub, DeployerK8sJob)
	}
	switch c.Health {
	case HealthHTTP, HealthAlways:
	default:
		return fmt.Errorf("unknown health checker %q (want %q or %q)", c.Health, HealthHTTP, HealthAlways)
	}
	if c.Retry.RetryCount() < 0 {
		return fmt.Errorf("retry count must not be negative")
	}
	if c.Retry.RetryDelay() < 0 {
		return fmt.Errorf("retry delay must not be negative")
	}
	if c.OperationTimeout.Std() <= 0 {
		return fmt.Errorf("operation timeout must be positive")
	}
	switch c.Database.Driver {
	case StoreMemory:
	case StorePostgres:
		if c.Database.DSN == "" {
			return fmt.Errorf("database dsn is required for the postgres driver")
		}
	default:
		return fmt.Errorf("unknown database driver %q", c.Database.Driver)
	}
	if len(c.Apps) == 0 {
		return fmt.Errorf("no applications configured")
	}

	if err := c.validateQAAgent(); err != nil {
		return err
	}
	if err := c.GoAround.validate("global"); err != nil {
		return err
	}
	for _, a := range c.Apps {
		if err := a.GoAround.validate("app " + a.Name); err != nil {
			return err
		}
	}
	if err := c.validateAI(); err != nil {
		return err
	}

	seen := map[string]bool{}
	for _, a := range c.Apps {
		if a.Name == "" {
			return fmt.Errorf("application with empty name")
		}
		if seen[a.Name] {
			return fmt.Errorf("duplicate application %q", a.Name)
		}
		seen[a.Name] = true
		if len(a.Rings) == 0 {
			return fmt.Errorf("application %q has no rings configured", a.Name)
		}
		if a.RolloutTimeout.Std() < 0 || (a.RolloutTimeout.Std() > 0 && a.RolloutTimeout.Std() >= c.OperationTimeout.Std()) {
			return fmt.Errorf("application %q rollout_timeout %s must be positive and shorter than operation_timeout %s", a.Name, a.RolloutTimeout.Std(), c.OperationTimeout.Std())
		}
		if loc := a.Location; loc != nil {
			if loc.Lat < -90 || loc.Lat > 90 {
				return fmt.Errorf("application %q location lat %v is out of range [-90, 90]", a.Name, loc.Lat)
			}
			if loc.Lng < -180 || loc.Lng > 180 {
				return fmt.Errorf("application %q location lng %v is out of range [-180, 180]", a.Name, loc.Lng)
			}
		}
		for rname, rc := range a.Rings {
			if !ring.IsValid(rname) {
				return fmt.Errorf("application %q references unknown ring %q", a.Name, rname)
			}
			if s := rc.HealthExpectStatus; s != 0 && (s < 100 || s > 599) {
				return fmt.Errorf("application %q ring %q has invalid health_expect_status %d (want an HTTP code 100-599, or 0 for any 2xx)", a.Name, rname, s)
			}
			if rc.HealthVersionField != "" && rc.HealthVersionHeader != "" {
				return fmt.Errorf("application %q ring %q sets both health_version_field and health_version_header (choose one)", a.Name, rname)
			}
			if err := validateAutoPromote(a, rname, rc); err != nil {
				return err
			}
			if err := validateLinks(fmt.Sprintf("application %q ring %q", a.Name, rname), rc.Links); err != nil {
				return err
			}
		}
		if err := validateLinks(fmt.Sprintf("application %q", a.Name), a.Links); err != nil {
			return err
		}
		if err := c.validateAppDeployer(a); err != nil {
			return err
		}
		if err := a.SecretScanning.validate(fmt.Sprintf("application %q secret_scanning", a.Name)); err != nil {
			return err
		}
		if err := validateDevOps(a); err != nil {
			return err
		}
		if err := validateMissions(a); err != nil {
			return err
		}
		if err := validatePromotionPolicy(a); err != nil {
			return err
		}
	}
	for _, a := range c.Apps {
		for _, dependency := range a.DependsOn {
			if dependency == "" {
				return fmt.Errorf("application %q has an empty depends_on entry", a.Name)
			}
			if dependency == a.Name {
				return fmt.Errorf("application %q must not depend on itself", a.Name)
			}
			if !seen[dependency] {
				return fmt.Errorf("application %q depends on unknown application %q", a.Name, dependency)
			}
		}
	}
	if err := c.SecurityPolicy.validate("security_policy"); err != nil {
		return err
	}
	if err := c.SecretScanning.validate("secret_scanning"); err != nil {
		return err
	}
	return c.validatePipelines()
}

// ProdRingName is the last ring in the pipeline — the one deploys into which
// are guarded by the production password.
func ProdRingName() string {
	all := ring.All()
	return all[len(all)-1].Name
}

// validateAutoPromote checks a ring's config-declared auto-promote setting.
// Only `true` is constrained: it needs somewhere to promote INTO, and it must
// not be the hands-free path into production.
func validateAutoPromote(a AppConfig, rname string, rc RingConfig) error {
	if rc.AutoPromote == nil || !*rc.AutoPromote {
		return nil
	}
	next, ok := ring.Next(rname)
	if !ok {
		return fmt.Errorf("application %q ring %q sets auto_promote: true but %q is the last ring — there is nothing to promote into", a.Name, rname, rname)
	}
	if _, ok := a.Rings[next.Name]; !ok {
		return fmt.Errorf("application %q ring %q sets auto_promote: true but its next ring %q is not configured for this app", a.Name, rname, next.Name)
	}
	// The production guard. Enabling auto-promote into the last ring requires
	// RP_PROD_PASSWORD at the API (see api.handleAutoPromote), precisely so
	// auto-promote cannot be used to sidestep that password. A config-declared
	// value never passes through that handler, so config is not allowed to open
	// that path at all — turn it on through the API, where the password is
	// checked.
	if next.Name == ProdRingName() {
		return fmt.Errorf("application %q ring %q sets auto_promote: true, which would promote into the production ring %q automatically; config must not enable that (it bypasses the production password) — enable it via PUT /api/apps/%s/rings/%s/auto-promote instead", a.Name, rname, next.Name, a.Name, rname)
	}
	return nil
}

// DeployerFor returns the effective deployer kind for an app: its own override
// if set, otherwise the global deployer.
func (c *Config) DeployerFor(a AppConfig) string {
	if a.Deployer != "" {
		return a.Deployer
	}
	return c.Deployer
}

// RingDeployerFor returns the effective deployer kind for one ring of an app:
// the ring's own override if set, otherwise the app's (DeployerFor).
func (c *Config) RingDeployerFor(a AppConfig, ring string) string {
	if rc, ok := a.Rings[ring]; ok && rc.Deployer != "" {
		return rc.Deployer
	}
	return c.DeployerFor(a)
}

// DeployerKinds returns every deployer kind an app uses: the app's and any
// ring override's. Each needs its config block.
func (c *Config) DeployerKinds(a AppConfig) map[string]bool {
	kinds := map[string]bool{c.DeployerFor(a): true}
	for _, rc := range a.Rings {
		if rc.Deployer != "" {
			kinds[rc.Deployer] = true
		}
	}
	return kinds
}

// validateAppDeployer checks an app's deployer selection and any deployer-
// specific requirements (e.g. github needs a github block + per-ring env).
func (c *Config) validateAppDeployer(a AppConfig) error {
	switch a.Deployer {
	case "", DeployerKubectl, DeployerLog, DeployerGitHub, DeployerK8sJob:
	default:
		return fmt.Errorf("application %q has unknown deployer %q", a.Name, a.Deployer)
	}
	for rname, rc := range a.Rings {
		switch rc.Deployer {
		case "", DeployerKubectl, DeployerLog, DeployerGitHub, DeployerK8sJob:
		default:
			return fmt.Errorf("application %q ring %q has unknown deployer %q", a.Name, rname, rc.Deployer)
		}
	}
	for kind := range c.DeployerKinds(a) {
		if err := c.validateDeployerKind(a, kind); err != nil {
			return err
		}
	}
	return nil
}

// validateDeployerKind checks the config block one deployer kind needs.
func (c *Config) validateDeployerKind(a AppConfig, kind string) error {
	switch kind {
	case DeployerGitHub:
		g := a.GitHub
		if g == nil {
			return fmt.Errorf("application %q uses the github deployer but has no `github` block", a.Name)
		}
		if g.Owner == "" || g.Repo == "" || g.Workflow == "" {
			return fmt.Errorf("application %q github block requires owner, repo and workflow", a.Name)
		}
		for rname, rc := range a.Rings {
			if rc.TargetEnv == "" {
				return fmt.Errorf("application %q ring %q needs target_env for the github deployer", a.Name, rname)
			}
		}
	case DeployerK8sJob:
		j := a.K8sJob
		if j == nil {
			return fmt.Errorf("application %q uses the k8sjob deployer but has no `k8sjob` block", a.Name)
		}
		if j.Image == "" {
			return fmt.Errorf("application %q k8sjob block requires an image", a.Name)
		}
		if j.ResolvedRetries() < 0 {
			return fmt.Errorf("application %q k8sjob retries must not be negative", a.Name)
		}
		if j.ResolvedTimeout() <= 0 {
			return fmt.Errorf("application %q k8sjob timeout must be positive", a.Name)
		}
		// restart_command alone would be silently ignored (restart is enabled
		// by restart_args), so refuse it rather than leave a dead setting.
		if len(j.RestartCommand) > 0 && !j.RestartEnabled() {
			return fmt.Errorf("application %q k8sjob restart_command requires restart_args", a.Name)
		}
		for _, arg := range j.RestartArgs {
			if strings.TrimSpace(arg) == "" {
				return fmt.Errorf("application %q k8sjob restart_args must not contain empty entries", a.Name)
			}
		}
	}
	return nil
}

// TokenEnvName returns the environment variable holding the API token.
func (g *GitHubDeployConfig) TokenEnvName() string {
	if g.TokenEnv != "" {
		return g.TokenEnv
	}
	return "RP_GITHUB_TOKEN"
}
