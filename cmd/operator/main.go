// Command operator runs the ai-operator controllers.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/text/language"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/clock"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/controller"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/pricing"
	"github.com/jonathanwiemers/ai-operator/internal/projectglob"
	"github.com/jonathanwiemers/ai-operator/internal/research"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/runner"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

// version is the operator's release (YEAR.MONTH.N), set at build time with
// -ldflags "-X main.version=<version>" (the Dockerfile's VERSION). A build
// without it is "dev", which never counts as a release: the companions of
// --self-project wait for a released operator.
var version = "dev"

func main() {
	var metricsAddr, probeAddr string
	var leaderElect bool
	var defaultAgentImage string
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metrics endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&leaderElect, "leader-elect", false, "Enable leader election for the controller manager.")
	flag.StringVar(&defaultAgentImage, "default-agent-image", "", "Agent image for AgentProjects that do not set spec.agents.image.")
	var defaultOwners string
	flag.StringVar(&defaultOwners, "default-owners", "", "Comma separated GitLab usernames mentioned when a task needs a human, for AgentProjects that do not set spec.notify.users.")
	var crossRepoAllowed string
	flag.StringVar(&crossRepoAllowed, "cross-repo-allowed-projects", "", "Comma separated GitLab projects any issue may change as its companion repository: full paths or globs ('*' within a segment, '**' across segments, e.g. my-group/**). Empty: cross-repo changes are off.")
	var crossRepoNever string
	flag.StringVar(&crossRepoNever, "cross-repo-never-projects", "", "Comma separated GitLab projects that are never a companion repository, even when --cross-repo-allowed-projects names them: full paths or globs ('*' within a segment, '**' across segments). Their content must stay out of agent pods.")
	var crossRepoPathLimits string
	flag.StringVar(&crossRepoPathLimits, "cross-repo-path-limits", "", `JSON list of {"project": full path or glob, "paths": [gitignore-style patterns]}: a companion change in a matching project may touch only the union of the matching entries' paths. No pattern may match .gitlab-ci.yml, .gitlab/ or the whole tree. Empty: companions may change the whole tree except the runner's fixed guard.`)
	var pilotReadNamespaces, agentNamespaces string
	var pilotRead controller.PilotClusterRead
	flag.StringVar(&pilotReadNamespaces, "pilot-cluster-read-namespaces", "", "Comma separated namespaces whose pods, pod logs and events the pilot may read: the agent namespaces and the operator's. It needs --agent-namespaces, --operator-namespace and --agent-service-account. Empty: the pilot does not read the cluster.")
	flag.StringVar(&agentNamespaces, "agent-namespaces", "", "Comma separated namespaces that host AgentProjects and have the pilot's service account, <agent-service-account>-pilot.")
	flag.StringVar(&pilotRead.OperatorNamespace, "operator-namespace", "", "The namespace the operator runs in.")
	flag.StringVar(&pilotRead.ServiceAccount, "agent-service-account", "", "The service account of the agent pods. Only the pilots of AgentProjects that use it get the account that may read the cluster.")
	var selfProject string
	flag.StringVar(&selfProject, "self-project", "", "Full path of the GitLab project this operator is built from (e.g. my-group/ai-operator). A companion of one of its merge requests lands once this operator runs a release that contains the merge. Empty: that project's companions follow the tag rule like any other.")
	var lessonsOperatorProject string
	flag.StringVar(&lessonsOperatorProject, "lessons-operator-project", "", "Full path of the GitLab project (e.g. my-group/ai-operator) that gets the issues of accepted lessons about the operator's built-in prompts. Empty: lessons runs propose changes to the project's own guidance only.")
	var agentLogLevel string
	flag.StringVar(&agentLogLevel, "agent-log-level", "info", "Log level (debug, info or error) of the agent pods of AgentProjects that do not set spec.agents.logLevel.")
	var agentLanguage string
	flag.StringVar(&agentLanguage, "agent-language", "en", "Language tag (BCP 47, e.g. en, de, pt-BR) every agent writes in. Empty: no language rule, the agents copy the language they read.")
	var webhookAddr string
	flag.StringVar(&webhookAddr, "webhook-bind-address", "", "The address the GitLab webhook receiver (POST "+webhook.Path+") binds to, on the leader only. Empty: no receiver.")
	var researchDB research.DatabaseConfig
	flag.StringVar(&researchDB.Host, "research-db-host", "", "Host of the research database. Empty: research is off. The owner login is read from AI_RESEARCH_DB_USER and AI_RESEARCH_DB_PASSWORD.")
	flag.IntVar(&researchDB.Port, "research-db-port", 5432, "Port of the research database.")
	flag.StringVar(&researchDB.Name, "research-db-name", "", "Name of the research database.")
	flag.StringVar(&researchDB.SSLMode, "research-db-sslmode", "require", "sslmode of the research database: disable, require, verify-ca or verify-full.")
	var researchGrants store.Grants
	var researchWriters string
	flag.StringVar(&researchGrants.Reader, "research-reader-role", "", "Role the research migrations grant read access to (the UI's login).")
	flag.StringVar(&researchWriters, "research-writer-roles", "", "Comma separated roles the research migrations grant write access to (the logins of research runs).")
	flag.StringVar(&researchGrants.ChatWriter, "research-chat-writer-role", "", "Role the research migrations grant chat insert access to (the UI's chat login).")
	var quickCandidates, deepCandidates string
	var maxUsagePercent int
	flag.StringVar(&quickCandidates, "research-candidates-quick", research.DefaultQuickCandidates, "Agents quick research runs without spec.agent try in order, comma separated engine/model[@effort]. AgentProject spec.research.candidates overrides them.")
	flag.StringVar(&deepCandidates, "research-candidates-deep", research.DefaultDeepCandidates, "Agents deep research runs without spec.agent try in order, like --research-candidates-quick.")
	flag.IntVar(&maxUsagePercent, "research-max-usage-percent", aiv1.DefaultResearchMaxUsagePercent, "Research runs on an agent only while every usage window of its engine is below this percentage (1-100); the rest is left to the factory.")
	var agentMaxUsagePercent int
	flag.IntVar(&agentMaxUsagePercent, "agent-max-usage-percent", int(aiv1.DefaultMaxUsagePercent), "Usage cap (1-100): no new autonomous agent run starts while a usage window of the claude engine is at or over this percentage. 100 turns the cap off; an AgentProject's spec.agents.maxUsagePercent overrides it.")
	opts := zap.Options{}
	opts.BindFlags(flag.CommandLine)
	var historyRetention time.Duration
	flag.DurationVar(&historyRetention, "history-retention", history.DefaultRetention, "How long the factory's history (comments, runs, CI, reviews, merges) and Desk chat messages are kept in the research database.")
	var pricingFile string
	flag.StringVar(&pricingFile, "pricing-file", "", "YAML file with model prices (USD per million tokens) to estimate the cost of agent calls that report tokens but no cost, such as cursor's. Empty: no estimates, such calls have no cost.")
	var jobsConfig string
	flag.StringVar(&jobsConfig, "jobs-config", "", "YAML file with the apps (clients) that may start AgentJobs, and their limits. It needs --jobs-bind-address. Empty: jobs are off and AgentJobs are not watched.")
	var jobsAddr string
	flag.StringVar(&jobsAddr, "jobs-bind-address", "", "The address the job API ("+jobs.Path+") binds to, on the leader only. It needs --jobs-config. Empty: no job API.")
	var deskURL string
	flag.StringVar(&deskURL, "desk-url", "", "Base URL of the Desk (the UI's externalURL). Empty: comments name the Desk without a link.")
	planCfg := controller.PlanConfig{MaxBudgetUSD: "5"}
	flag.DurationVar(&planCfg.IdleTimeout, "plan-idle-timeout", 30*time.Minute, "How long an AgentPlan pod stays after the last message before it ends (phase Idle).")
	flag.DurationVar(&planCfg.Retention, "plan-retention", 720*time.Hour, "How long AgentPlans are kept after their last message or creation.")
	flag.StringVar(&planCfg.MaxBudgetUSD, "plan-max-budget-usd", "5", "Default spend cap per AgentPlan in USD (decimal string).")
	var rateLimitReserve int
	flag.IntVar(&rateLimitReserve, "gitlab-ratelimit-reserve", 20, "Requests of GitLab's per-minute bucket that background reads leave to work calls: at or below it they wait for the reset.")
	flag.Parse()
	gitlab.SetRateLimitReserve(rateLimitReserve)
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	setupLog := ctrl.Log.WithName("setup")
	setupLog.Info("ai-operator starting", "version", version, "selfProject", selfProject)
	podBroker, brokerErr := podBrokerFromEnv()
	if brokerErr != nil {
		setupLog.Error(brokerErr, "invalid OIDC broker configuration")
		os.Exit(1)
	}
	if err := planCfg.Validate(); err != nil {
		setupLog.Error(err, "invalid plan configuration (--plan-idle-timeout, --plan-retention, --plan-max-budget-usd)")
		os.Exit(1)
	}
	pathLimits, err := crossRepoConfig(crossRepoAllowed, crossRepoNever, crossRepoPathLimits)
	if err != nil {
		setupLog.Error(err, "invalid cross-repo configuration")
		os.Exit(1)
	}
	planCfg.CrossRepoAllowed, planCfg.CrossRepoNever, planCfg.CrossRepoPathLimits = projectList(crossRepoAllowed), projectList(crossRepoNever), pathLimits
	pilotRead.Namespaces, pilotRead.AgentNamespaces = projectList(pilotReadNamespaces), projectList(agentNamespaces)
	if err := pilotRead.Validate(); err != nil {
		setupLog.Error(err, "invalid cluster read configuration of the pilot")
		os.Exit(1)
	}
	switch aiv1.LogLevel(agentLogLevel) {
	case aiv1.LogLevelDebug, aiv1.LogLevelInfo, aiv1.LogLevelError:
	default:
		setupLog.Error(nil, "invalid --agent-log-level, want debug, info or error", "value", agentLogLevel)
		os.Exit(1)
	}
	if err := validAgentLanguage(agentLanguage); err != nil {
		setupLog.Error(err, "invalid --agent-language, want a BCP 47 language tag such as en or de, or empty", "value", agentLanguage)
		os.Exit(1)
	}
	if !validPercent(agentMaxUsagePercent) {
		setupLog.Error(nil, "invalid --agent-max-usage-percent, want 1 to 100", "value", agentMaxUsagePercent)
		os.Exit(1)
	}
	var prices *pricing.Table
	if pricingFile != "" {
		var err error
		if prices, err = pricing.Load(pricingFile); err != nil {
			setupLog.Error(err, "invalid --pricing-file", "path", pricingFile)
			os.Exit(1)
		}
	}
	jobClients, err := loadJobClients(jobsConfig, jobsAddr)
	if err != nil {
		setupLog.Error(err, "invalid job API configuration (--jobs-config, --jobs-bind-address)", "path", jobsConfig)
		os.Exit(1)
	}
	// Research is on exactly with a database host. The research controller
	// waits for researchSetup's Ready and uses researchDB for its pods.
	var candidates aiv1.ResearchCandidates
	var researchSetup *research.Database
	if researchDB.Host != "" {
		owner, err := researchDB.Login(os.Getenv("AI_RESEARCH_DB_USER"), os.Getenv("AI_RESEARCH_DB_PASSWORD"))
		if err != nil {
			setupLog.Error(err, "invalid research database configuration (--research-db-*, AI_RESEARCH_DB_USER, AI_RESEARCH_DB_PASSWORD)")
			os.Exit(1)
		}
		for w := range strings.SplitSeq(researchWriters, ",") {
			if w = strings.TrimSpace(w); w != "" {
				researchGrants.Writers = append(researchGrants.Writers, w)
			}
		}
		var errQuick, errDeep error
		candidates.Quick, errQuick = research.ParseCandidates(quickCandidates)
		candidates.Deep, errDeep = research.ParseCandidates(deepCandidates)
		if err := errors.Join(errQuick, errDeep); err != nil {
			setupLog.Error(err, "invalid --research-candidates-quick or --research-candidates-deep")
			os.Exit(1)
		}
		if maxUsagePercent < 1 || maxUsagePercent > 100 {
			setupLog.Error(nil, "invalid --research-max-usage-percent, want 1 to 100", "value", maxUsagePercent)
			os.Exit(1)
		}
		researchSetup = research.NewDatabase(owner, researchGrants, clock.RealClock{}, ctrl.Log.WithName("research-db"))
	}

	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(aiv1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         leaderElect,
		LeaderElectionID:       "ai-operator.ai.wiemers.me",
	})
	if err != nil {
		setupLog.Error(err, "unable to create manager")
		os.Exit(1)
	}

	// The stall check and the pilot's stall evidence read the agent pods'
	// logs (pods/log get).
	podLogs := controller.NewPodLogs(kubernetes.NewForConfigOrDie(mgr.GetConfig()))
	projects := &controller.AgentProjectReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
		NewGitLab: func(baseURL, token string) gitlab.API {
			return gitlab.New(baseURL, token)
		},
		Broker:                 podBroker,
		DefaultOwners:          notify.Usernames(strings.Split(defaultOwners, ",")),
		CrossRepoAllowed:       projectList(crossRepoAllowed),
		CrossRepoNever:         projectList(crossRepoNever),
		CrossRepoPathLimits:    pathLimits,
		SelfProject:            aiv1.NormalizeProject(selfProject),
		LessonsOperatorProject: aiv1.NormalizeProject(lessonsOperatorProject),
		BuiltInPrompts:         runner.BuiltInPrompts(),
		Version:                version,
		Research:               researchDB.Host != "",
		Jobs:                   jobClients != nil,
		MaxUsagePercent:        int32(agentMaxUsagePercent), // #nosec G115 -- checked to be 1 to 100 at start
		DeskURL:                deskURL,
		Logs:                   podLogs,
	}
	// The history needs the research database; it records task changes and
	// the comments the project reconciler reads.
	ctx := ctrl.SetupSignalHandler()
	if researchSetup != nil {
		recorder := history.NewRecorder(researchSetup, historyRetention, clock.RealClock{}, ctrl.Log.WithName("history"))
		recorder.Pricing = prices
		utilruntime.Must(mgr.Add(recorder))
		if err := history.Watch(ctx, mgr.GetCache(), recorder, time.Now); err != nil {
			setupLog.Error(err, "unable to watch AgentTasks for the history")
			os.Exit(1)
		}
		projects.History = recorder
		projects.Spend = researchSetup
		projects.FollowUps = researchSetup
		projects.ChatContext = researchSetup
		projects.Requirements = researchSetup
		projects.LessonsDB = researchSetup
		projects.HistoryRetention = historyRetention
		projects.Backfill = history.NewBackfill(researchSetup, historyRetention, clock.RealClock{}, ctrl.Log.WithName("backfill"))
		researchSetup.SetHistoryRetention(historyRetention)
	}
	// Desk chat commands, GitLab webhooks and project sets wake the project
	// reconciler, and the receiver and the sets record deliveries. Without
	// any of them nothing wakes or records, and the projects poll as before.
	// The bot's own writes cause deliveries too: one sync per project per
	// 5 s, with a trailing one for the last delivery.
	waker := webhook.NewWaker(5*time.Second, 100, clock.RealClock{})
	projects.Wakes = waker.Events()
	projects.Deliveries = webhook.NewDeliveries(clock.RealClock{})
	// A delivery to a set's hook on a dormant project discovers the group at
	// once, at most once per 30 s per set.
	setWaker := webhook.NewWaker(30*time.Second, 100, clock.RealClock{})
	sets := &controller.AgentProjectSetReconciler{
		Client:    mgr.GetClient(),
		Scheme:    mgr.GetScheme(),
		APIReader: mgr.GetAPIReader(),
		NewDiscoverer: func(baseURL, token string) gitlab.Discoverer {
			return gitlab.New(baseURL, token)
		},
		Deliveries: projects.Deliveries,
		Wake:       waker.Wake,
		Wakes:      setWaker.Events(),
		SendWake:   setWaker.Wake,
	}
	if webhookAddr != "" {
		// Job events are recorded on the AgentTasks and wake nothing.
		ciJobs := controller.NewCIJobsReconciler(mgr.GetClient(), projects)
		if err := ciJobs.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "CIJobs")
			os.Exit(1)
		}
		utilruntime.Must(mgr.Add(&webhook.Server{
			Addr: webhookAddr,
			Handler: &webhook.Receiver{Reader: mgr.GetClient(), Wake: waker.Wake, WakeSet: sets.WakeSet,
				Deliveries: projects.Deliveries, Jobs: ciJobs, Log: ctrl.Log.WithName("webhook")},
		}))
	}
	if err := projects.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "AgentProject")
		os.Exit(1)
	}
	if err := sets.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "AgentProjectSet")
		os.Exit(1)
	}
	// The fit check reads nodes from the cache; a List on a type the operator
	// may not watch would block until its informer syncs, so ask first.
	nodeFit, err := controller.NodeAccess(ctx, mgr.GetClient())
	if !nodeFit {
		setupLog.Info("node fit check off: no permission to list nodes, project caps only", "error", err)
	}
	if err := (&controller.AgentTaskReconciler{
		Client:               mgr.GetClient(),
		Scheme:               mgr.GetScheme(),
		DefaultAgentImage:    defaultAgentImage,
		DefaultAgentLogLevel: aiv1.LogLevel(agentLogLevel),
		AgentLanguage:        agentLanguage,
		APIReader:            mgr.GetAPIReader(),
		DeskURL:              deskURL,
		CrossRepoAllowed:     projectList(crossRepoAllowed),
		CrossRepoNever:       projectList(crossRepoNever),
		CrossRepoPathLimits:  pathLimits,
		PilotRead:            pilotRead,
		Broker:               podBroker,
		Logs:                 podLogs,
		NodeFit:              nodeFit,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "AgentTask")
		os.Exit(1)
	}

	if jobClients != nil {
		agentJobs := &controller.AgentJobReconciler{
			Client:               mgr.GetClient(),
			APIReader:            mgr.GetAPIReader(),
			Scheme:               mgr.GetScheme(),
			Clients:              *jobClients,
			DefaultAgentImage:    defaultAgentImage,
			DefaultAgentLogLevel: aiv1.LogLevel(agentLogLevel),
			HistoryRetention:     historyRetention,
			Pricing:              prices,
			Broker:               podBroker,
		}
		if researchSetup != nil { // a nil *Database in DB would not be a nil interface
			agentJobs.DB = researchSetup
		}
		if err := agentJobs.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "AgentJob")
			os.Exit(1)
		}
		if err := (&controller.AgentJobCallbackReconciler{
			Client: mgr.GetClient(),
			// Without the cache: a rotated callbackSecret works at once.
			Callbacks: jobs.NewCallbacks(*jobClients, mgr.GetAPIReader(), &http.Client{}),
		}).SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "AgentJobCallback")
			os.Exit(1)
		}
		jobsLog := ctrl.Log.WithName("jobs")
		utilruntime.Must(mgr.Add(&jobs.Server{Addr: jobsAddr, Handler: &jobs.API{
			Login:  jobs.NewLogin(jobClients, mgr.GetClient(), &http.Client{}, jobsLog),
			Client: mgr.GetClient(),
			Reader: mgr.GetAPIReader(),
			Log:    jobsLog,
		}}))
	}

	if researchSetup != nil {
		utilruntime.Must(mgr.Add(researchSetup))
		if err := (&controller.AgentResearchReconciler{
			Client:               mgr.GetClient(),
			Scheme:               mgr.GetScheme(),
			APIReader:            mgr.GetAPIReader(),
			DB:                   researchSetup,
			DBConn:               researchDB,
			DefaultAgentImage:    defaultAgentImage,
			DefaultAgentLogLevel: aiv1.LogLevel(agentLogLevel),
			AgentLanguage:        agentLanguage,
			Candidates:           candidates,
			MaxUsagePercent:      int32(maxUsagePercent),      // #nosec G115 -- checked to be 1 to 100 above, where the research database is set up
			AgentMaxUsagePercent: int32(agentMaxUsagePercent), // #nosec G115 -- checked to be 1 to 100 at start
			HistoryRetention:     historyRetention,
			Pricing:              prices,
			Broker:               podBroker,
		}).SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "AgentResearch")
			os.Exit(1)
		}
		// Plans talk through the chat, which needs the research database.
		plans := &controller.AgentPlanReconciler{
			Client:               mgr.GetClient(),
			Scheme:               mgr.GetScheme(),
			Config:               planCfg,
			DB:                   researchSetup,
			HistoryRetention:     historyRetention,
			DefaultAgentImage:    defaultAgentImage,
			DefaultAgentLogLevel: aiv1.LogLevel(agentLogLevel),
			AgentLanguage:        agentLanguage,
			Broker:               podBroker,
		}
		if err := plans.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "AgentPlan")
			os.Exit(1)
		}
		chat := &controller.Chat{
			Client:    mgr.GetClient(),
			APIReader: mgr.GetAPIReader(),
			DB:        researchSetup,
			Retention: historyRetention,
			Log:       ctrl.Log.WithName("chat"),
			Wake:      waker.Wake,
			Plan:      planCfg,
			WakePlan:  plans.Wake,
		}
		utilruntime.Must(mgr.Add(chat))
		if err := chat.SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "Chat")
			os.Exit(1)
		}
	}

	utilruntime.Must(mgr.AddHealthzCheck("healthz", healthz.Ping))
	utilruntime.Must(mgr.AddReadyzCheck("readyz", healthz.Ping))

	setupLog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

// projectList splits a comma separated list of project paths, without
// blanks and empty entries.
func projectList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.Trim(strings.TrimSpace(p), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// validAgentLanguage reports whether s is a usable --agent-language: empty
// (no language rule) or a BCP 47 language tag.
func validAgentLanguage(s string) error {
	if s == "" {
		return nil
	}
	_, err := language.Parse(s)
	return err
}

// validPercent reports whether v is a usable usage cap: 1 to 100.
func validPercent(v int) bool { return v >= 1 && v <= 100 }

// crossRepoConfig checks the cross-repo flags: every entry of
// --cross-repo-allowed-projects and --cross-repo-never-projects is a valid
// project glob, and --cross-repo-path-limits parses (aiv1.ParsePathLimits).
// It returns the path limits; an error names the flag.
func crossRepoConfig(allowed, never, pathLimits string) ([]aiv1.PathLimit, error) {
	for _, f := range []struct{ name, value string }{
		{"--cross-repo-allowed-projects", allowed},
		{"--cross-repo-never-projects", never},
	} {
		for _, p := range projectList(f.value) {
			if err := projectglob.Validate(p); err != nil {
				return nil, fmt.Errorf("invalid project glob in %s: %w", f.name, err)
			}
		}
	}
	limits, err := aiv1.ParsePathLimits(pathLimits)
	if err != nil {
		return nil, fmt.Errorf("invalid --cross-repo-path-limits: %w", err)
	}
	return limits, nil
}

// loadJobClients reads the clients of the job API, nil without both flags.
func loadJobClients(config, addr string) (*jobs.Config, error) {
	switch {
	case config == "" && addr == "":
		return nil, nil
	case config == "":
		return nil, errors.New("--jobs-bind-address needs --jobs-config")
	case addr == "":
		return nil, errors.New("--jobs-config needs --jobs-bind-address")
	}
	return jobs.Load(config)
}
