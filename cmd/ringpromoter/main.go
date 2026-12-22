// Command ringpromoter runs the Ring Promoter control-plane service: an
// HTTP API + embedded web UI that promotes application versions through the
// shared deployment rings.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/example/ring-promoter/internal/api"
	"github.com/example/ring-promoter/internal/changerequest"
	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/diagnose"
	"github.com/example/ring-promoter/internal/executor"
	"github.com/example/ring-promoter/internal/executor/k8sjob"
	"github.com/example/ring-promoter/internal/health"
	"github.com/example/ring-promoter/internal/llm/claude"
	"github.com/example/ring-promoter/internal/llm/ollama"
	"github.com/example/ring-promoter/internal/metrics"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/opsauth"
	"github.com/example/ring-promoter/internal/promoter"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
	"github.com/example/ring-promoter/internal/web"
)

// Build metadata, injected at build time via -ldflags "-X main.version=..."
// (see Dockerfile). Defaults keep local `go run` working without flags.
var (
	version   = "dev"
	commit    = "none"
	buildTime = "unknown"
)

func main() {
	configPath := flag.String("config", envOr("RP_CONFIG_FILE", "config.yaml"), "path to the config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	scanDir := flag.String("scan-secrets", "", "scan a directory for leaked secrets with the built-in scanner, print findings (masked) and exit 1 if any; for CI and pre-commit hooks")
	flag.Parse()
	if *scanDir != "" {
		os.Exit(runSecretScan(*scanDir))
	}
	if *showVersion {
		fmt.Printf("ring-promoter %s (commit %s, built %s)\n", version, commit, buildTime)
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(*configPath, logger); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(configPath string, logger *slog.Logger) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := buildStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.Close()

	deployers, defaultDeployer, err := buildDeployers(cfg, logger)
	if err != nil {
		return err
	}
	prom := promoter.New(cfg, st, deployers, defaultDeployer, buildChecker(cfg), logger)

	// Apply config-declared auto-promote settings before anything can act on
	// stale stored state. Rings that do not declare the field keep whatever the
	// API last set. Failing here is deliberate: starting up with a ring
	// auto-promoting against config is worse than not starting.
	if err := prom.ReconcileAutoPromote(ctx); err != nil {
		return err
	}

	// Change-request validators for apps whose promotion policy gates rings
	// behind a valid CR code (validated against JIRA or another business
	// system). Built up-front so a missing token fails fast at start-up.
	crValidators, err := buildChangeRequestValidators(cfg, logger)
	if err != nil {
		return err
	}
	prom.SetChangeRequestValidators(crValidators)

	// AI failure diagnosis and test plans (optional): Claude when an API key
	// is set, else Ollama when both its URL and JWT secret are set.
	var diag api.Diagnoser
	switch {
	case cfg.Claude.Enabled():
		diag = diagnose.New(claude.New(cfg.Claude.APIKey, cfg.Claude.Model, logger), logger)
		logger.Info("ai diagnosis enabled", "provider", "claude", "model", cfg.Claude.Model)
	case cfg.Ollama.Enabled():
		diag = diagnose.New(ollama.New(cfg.Ollama.URL, cfg.Ollama.Model, cfg.Ollama.JWTSecret, logger), logger)
		logger.Info("ai diagnosis enabled", "provider", "ollama", "url", cfg.Ollama.URL, "model", cfg.Ollama.Model)
	default:
		logger.Info("ai diagnosis disabled (set RP_CLAUDE_API_KEY, or ollama.url and RP_OLLAMA_JWT_SECRET, to enable)")
	}

	// Publish build metadata as the ringpromoter_build_info gauge (scraped from
	// /metrics), mirroring the same fields the /version endpoint reports.
	metrics.SetBuildInfo(metrics.BuildInfo{
		Version:   version,
		Commit:    commit,
		BuildDate: buildTime,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS,
		Arch:      runtime.GOARCH,
	})

	// Built-in observability: probe every ring's health URL continuously so
	// the console can show uptime, latency vs baseline and error budgets, and
	// so an enforced SLO can act as a promotion checkpoint.
	if !cfg.Observability.Disabled {
		obsStore := observe.NewStore(cfg.Observability.RetentionOr())
		prom.SetObserver(obsStore, cfg.Observability.IntervalOr())
		w := &observe.Watcher{
			Store:    obsStore,
			Interval: cfg.Observability.IntervalOr(),
			Targets:  prom.ObserveTargets,
			OnSample: func(app, ringName string, smp observe.Sample) {
				metrics.ObserveProbe(app, ringName, smp.Up, float64(smp.LatencyMs)/1000)
				if rem, ok := prom.BudgetRemaining(app, ringName); ok {
					metrics.SetErrorBudget(app, ringName, rem)
				}
			},
		}
		go w.Run(ctx)
		logger.Info("ring prober started", "interval", cfg.Observability.IntervalOr(), "retention", cfg.Observability.RetentionOr())
	}

	// The AI crew that staffs the checkpoints (pilot / copilot / autopilot).
	if crew := buildCrew(cfg, logger); len(crew) > 0 {
		prom.SetCrew(crew)
		logger.Info("ai crew ready", "agents", len(crew), "default_flight_mode", cfg.AI.DefaultFlightMode)
	}

	// Missions: measure every standing goal on an interval; the crew is
	// asked for suggestions when one slips.
	prom.OnMission = metrics.SetMission
	go prom.RunMissions(ctx, 45*time.Second)
	logger.Info("missions started", "interval", cfg.Missions.IntervalOr(), "auto_suggest", cfg.Missions.AutoSuggestOn())

	srv := api.NewServer(prom, cfg.APIToken, cfg.ProdPassword, web.Handler(), cfg.OperationTimeout.Std(), logger,
		api.BuildInfo{Version: version, Commit: commit, BuildTime: buildTime}, diag)
	// Lets a console served by another Ring Promoter switch to this one.
	srv.SetCORSOrigins(api.ParseCORSOrigins(os.Getenv("RP_CORS_ORIGINS")))

	// "Login with OpsAPI" for the console and the app. An incomplete setup
	// leaves it off instead of failing: the API token still gets people in.
	switch login := cfg.OpsAPILogin; {
	case login.Enabled():
		signIn, err := opsauth.New(login)
		if err != nil {
			return err
		}
		srv.SetSignIn(signIn)
		logger.Info("opsapi login enabled", "url", login.URL, "public_url", login.PublicURL,
			"allowed_emails", len(login.AllowedEmails), "allowed_namespaces", login.AllowedNamespaces, "allowed_roles", login.AllowedRoles)
		if login.SessionSecret == "" {
			logger.Warn("RP_SESSION_SECRET is not set: every restart signs people out")
		}
	case login.URL != "":
		logger.Warn("opsapi login is off: nobody is allowed to sign in; set RP_OPSAPI_ALLOWED_EMAILS, RP_OPSAPI_ALLOWED_NAMESPACES or RP_OPSAPI_ALLOWED_ROLES")
	}

	// Resolve operations a previous process left mid-deploy (it was restarted
	// while a seed/promote/rollback was in flight) so their outcomes land in
	// ring state and history instead of being lost. Runs as background jobs.
	srv.ResumePendingOps(ctx)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Graceful shutdown on SIGINT/SIGTERM.
	go func() {
		<-ctx.Done()
		logger.Info("shutdown signal received, draining")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "err", err)
		}
	}()

	logger.Info("ring promoter started",
		"addr", cfg.ListenAddr, "deployer", cfg.Deployer, "health", cfg.Health,
		"store", cfg.Database.Driver, "apps", len(cfg.Apps), "rings", ring.Names(),
		"qa_agent", cfg.QAAgent.Enabled())

	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("stopped")
	return nil
}

func buildStore(ctx context.Context, cfg *config.Config) (store.Store, error) {
	switch cfg.Database.Driver {
	case config.StorePostgres:
		return store.NewPostgres(ctx, cfg.Database.DSN)
	default:
		return store.NewMemory(), nil
	}
}

// buildDeployers constructs one deployer per application (honoring an app's
// `deployer` override) plus a default deployer for anything unlisted. Shared
// mechanisms (kubectl, log, the k8sjob executor) are instantiated once; the
// github and k8sjob deployers are per-app because each app carries its own
// workflow/Job configuration.
func buildDeployers(cfg *config.Config, logger *slog.Logger) (map[string]deployer.Deployer, deployer.Deployer, error) {
	var kubectlDep, logDep deployer.Deployer
	shared := func(kind string) deployer.Deployer {
		switch kind {
		case config.DeployerKubectl:
			if kubectlDep == nil {
				kubectlDep = deployer.NewKubectlDeployer(logger, 2*time.Minute)
			}
			return kubectlDep
		default:
			if logDep == nil {
				logDep = deployer.NewLogDeployer(logger)
			}
			return logDep
		}
	}

	// The Kubernetes Job executor is stateless and shared by every k8sjob app;
	// each app maps its own config onto the Spec.
	var k8sExec *k8sjob.Executor
	sharedK8sExec := func() *k8sjob.Executor {
		if k8sExec == nil {
			k8sExec = k8sjob.New(logger, k8sjob.Options{})
		}
		return k8sExec
	}

	perApp := make(map[string]deployer.Deployer, len(cfg.Apps))
	for _, app := range cfg.Apps {
		// One deployer per kind this app uses (app-level + ring overrides).
		byKind := make(map[string]deployer.Deployer, 2)
		build := func(kind string) (deployer.Deployer, error) {
			if d, ok := byKind[kind]; ok {
				return d, nil
			}
			var d deployer.Deployer
			switch kind {
			case config.DeployerGitHub:
				gd, err := buildGitHubDeployer(app, logger)
				if err != nil {
					return nil, err
				}
				d = gd
			case config.DeployerK8sJob:
				d = buildK8sJobDeployer(app, logger, sharedK8sExec())
			case config.DeployerKubectl:
				d = shared(config.DeployerKubectl)
			default:
				d = shared(config.DeployerLog)
			}
			byKind[kind] = d
			return d, nil
		}
		appKind := cfg.DeployerFor(app)
		def, err := build(appKind)
		if err != nil {
			return nil, nil, err
		}
		byRing := map[string]deployer.Deployer{}
		for ring := range app.Rings {
			if kind := cfg.RingDeployerFor(app, ring); kind != appKind {
				d, err := build(kind)
				if err != nil {
					return nil, nil, err
				}
				byRing[ring] = d
			}
		}
		if len(byRing) == 0 {
			perApp[app.Name] = def
		} else {
			perApp[app.Name] = deployer.RingRouter(def, byRing)
		}
	}

	// Default for any app not explicitly mapped (defensive; every app is mapped
	// above). A global "github"/"k8sjob" default has no per-app config, so fall
	// back to the log deployer for the default slot.
	def := shared(cfg.Deployer)
	return perApp, def, nil
}

// buildK8sJobDeployer maps one app's k8sjob config onto the execution
// abstraction: the spec function translates each Deploy(target, version) into
// the Job to run, and the ExecDeployer adapter drives it (status polling, log
// streaming, cancellation) behind the ordinary Deployer contract.
func buildK8sJobDeployer(app config.AppConfig, logger *slog.Logger, ex *k8sjob.Executor) deployer.Deployer {
	j := app.K8sJob // guaranteed non-nil by config validation
	specFor := k8sJobSpec(j)
	d := deployer.FromExecutor(logger, ex, specFor, j.ResolvedPollInterval())
	if j.RestartEnabled() {
		d.WithRestartSpec(k8sJobRestartSpec(j, specFor))
	}
	return d
}

// k8sJobSpec maps Deploy(target, version) onto the app's deploy Job.
func k8sJobSpec(j *config.K8sJobConfig) deployer.SpecFunc {
	return func(t deployer.Target, version string) (executor.Spec, error) {
		env := make(map[string]string, len(j.Env)+5)
		for k, v := range j.Env {
			env[k] = v
		}
		// The runner contract. TargetEnv falls back to the ring name so
		// scripts always receive a concrete environment.
		env[executor.EnvApp] = t.App
		env[executor.EnvRing] = t.Ring
		env[executor.EnvVersion] = version
		targetEnv := t.TargetEnv
		if targetEnv == "" {
			targetEnv = t.Ring
		}
		env[executor.EnvTargetEnv] = targetEnv

		tolerations := make([]executor.Toleration, 0, len(j.Tolerations))
		for _, tol := range j.Tolerations {
			tolerations = append(tolerations, executor.Toleration(tol))
		}

		return executor.Spec{
			App:               t.App,
			Ring:              t.Ring,
			Image:             j.Image,
			Command:           j.Command,
			Args:              j.Args,
			Env:               env,
			EnvFromSecrets:    j.EnvFromSecrets,
			EnvFromConfigMaps: j.EnvFromConfigMaps,
			ImagePullSecrets:  j.ImagePullSecrets,
			Namespace:         j.ResolvedNamespace(),
			ServiceAccount:    j.ServiceAccount,
			Resources:         executor.Resources(j.Resources),
			NodeSelector:      j.NodeSelector,
			HostNetwork:       j.HostNetwork,
			Tolerations:       tolerations,
			Affinity:          j.Affinity,
			SecurityContext:   securityContextOf(j.SecurityContext),
			Timeout:           j.ResolvedTimeout(),
			Retries:           j.ResolvedRetries(),
			TTLAfterFinish:    j.ResolvedTTL(),
			Labels:            j.Labels,
			Annotations:       j.Annotations,
		}, nil
	}
}

// k8sJobRestartSpec builds the restart Job: the deploy Job for the ring's
// current version (same image, service account, env, resources, timeout, ttl)
// with the restart command/args and the restart half of the runner contract.
func k8sJobRestartSpec(j *config.K8sJobConfig, specFor deployer.SpecFunc) deployer.RestartSpecFunc {
	return func(t deployer.Target, req deployer.RestartRequest) (executor.Spec, error) {
		spec, err := specFor(t, req.Version)
		if err != nil {
			return executor.Spec{}, err
		}
		spec.Command = j.ResolvedRestartCommand()
		spec.Args = j.RestartArgs
		spec.Env[executor.EnvAction] = "restart"
		spec.Env[executor.EnvRestartDeployments] = strings.Join(req.Deployments, " ")
		return spec, nil
	}
}

// securityContextOf maps an app's optional k8sjob security_context config onto
// the executor Spec, or returns nil when the app requested none.
func securityContextOf(sc *config.K8sJobSecurityContext) *executor.SecurityContext {
	if sc == nil {
		return nil
	}
	return &executor.SecurityContext{
		Privileged:             sc.Privileged,
		RunAsUser:              sc.RunAsUser,
		RunAsGroup:             sc.RunAsGroup,
		RunAsNonRoot:           sc.RunAsNonRoot,
		ReadOnlyRootFilesystem: sc.ReadOnlyRootFilesystem,
	}
}

func buildGitHubDeployer(app config.AppConfig, logger *slog.Logger) (deployer.Deployer, error) {
	g := app.GitHub // guaranteed non-nil by config validation
	token := os.Getenv(g.TokenEnvName())
	if token == "" {
		return nil, fmt.Errorf("app %q uses the github deployer but env %s is empty", app.Name, g.TokenEnvName())
	}
	cfg := deployer.GitHubActionsConfig{
		Owner:        g.Owner,
		Repo:         g.Repo,
		Workflow:     g.Workflow,
		Ref:          g.Ref,
		VersionAsRef: g.VersionAsRef,
		DeployMode:   g.DeployMode,
		EnvInput:     g.EnvInput,
		VersionInput: g.VersionInput,
		ModeInput:    g.ModeInput,
		ExtraInputs:  g.ExtraInputs,
		Token:        token,
		APIBaseURL:   g.APIBaseURL,
	}
	if g.PollInterval != nil {
		cfg.PollInterval = g.PollInterval.Std()
	}
	if g.RunLookupTimeout != nil {
		cfg.RunLookupTimeout = g.RunLookupTimeout.Std()
	}
	d := deployer.NewGitHubActionsDeployer(logger, cfg, nil)
	if !g.VerifiesVersion() {
		// The promoted version is not a ref of Owner/Repo, so validating it
		// there would reject every deploy. See GitHubDeployConfig.VerifyVersion.
		return deployer.WithoutVersionSource(d), nil
	}
	return d, nil
}

// buildChangeRequestValidators constructs one change-request validator per app
// whose promotion policy enables the change-request gate. The "test" provider
// (or an app with no CR system) uses the demo-only validator; the "jira"
// provider reads its API token from the env var named by the config.
func buildChangeRequestValidators(cfg *config.Config, logger *slog.Logger) (map[string]changerequest.Validator, error) {
	out := make(map[string]changerequest.Validator)
	for _, app := range cfg.Apps {
		pol := app.PromotionPolicy
		if pol == nil || pol.ChangeRequest == nil {
			continue
		}
		switch pol.ChangeRequest.ProviderKind() {
		case config.CRProviderJIRA:
			j := pol.ChangeRequest.JIRA // guaranteed non-nil by config validation
			token := os.Getenv(j.TokenEnvName())
			if token == "" {
				return nil, fmt.Errorf("app %q change_request uses the jira provider but env %s is empty", app.Name, j.TokenEnvName())
			}
			out[app.Name] = changerequest.NewJIRA(changerequest.JIRAParams{
				BaseURL:         j.BaseURL,
				Email:           j.Email,
				Token:           token,
				AllowedStatuses: j.AllowedStatuses,
				ProjectKeys:     j.ProjectKeys,
				Log:             logger,
			})
			logger.Info("change-request gate enabled", "app", app.Name, "provider", "jira", "base_url", j.BaseURL)
		default:
			out[app.Name] = changerequest.Test{}
			logger.Info("change-request gate enabled", "app", app.Name, "provider", "test (demo code only)")
		}
	}
	return out, nil
}

func buildChecker(cfg *config.Config) health.Checker {
	switch cfg.Health {
	case config.HealthHTTP:
		return health.NewHTTPChecker(5 * time.Second)
	default:
		return health.AlwaysHealthy{}
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
