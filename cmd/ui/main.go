// Command ui serves the read-only web UI of the ai-operator.
package main

import (
	"context"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/ui"
	"github.com/jonathanwiemers/ai-operator/web"
)

// version is the release (YEAR.MONTH.N) the image was built as; "dev" for a local build.
var version = "dev"

func main() {
	var configFile, bindAddr, probeAddr, selfProject, lessonsOperatorProject string
	var historyRetention time.Duration
	flag.StringVar(&configFile, "config", "/etc/ai-operator-ui/config.yaml", "The UI's config file.")
	flag.StringVar(&bindAddr, "bind-address", ":9080", "The address the UI binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.DurationVar(&historyRetention, "history-retention", history.DefaultRetention, "How long Desk chat messages are kept (expires_at on insert); match the operator's --history-retention.")
	flag.StringVar(&selfProject, "self-project", "", "Full path of the GitLab project this operator is built from (e.g. my-group/ai-operator); the project whose releases the Desk shows. Empty: the Desk shows no release.")
	flag.StringVar(&lessonsOperatorProject, "lessons-operator-project", "", "Full path of the GitLab project (e.g. my-group/ai-operator) that gets the issues of accepted lessons about the operator's built-in prompts; match the operator's flag. Empty: such lessons cannot be accepted.")
	var rateLimitReserve int
	flag.IntVar(&rateLimitReserve, "gitlab-ratelimit-reserve", 20, "Requests of GitLab's per-minute bucket that the Desk's background reads leave to work calls: at or below it they wait for the reset.")
	opts := zap.Options{}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()
	gitlab.SetRateLimitReserve(rateLimitReserve)
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	log := ctrl.Log.WithName("ui")

	cfg, err := ui.LoadConfig(configFile, bindAddr)
	if err != nil {
		log.Error(err, "invalid configuration")
		os.Exit(1)
	}

	scheme := runtime.NewScheme()
	utilruntime.Must(aiv1.AddToScheme(scheme))
	c, err := cache.New(ctrl.GetConfigOrDie(), cache.Options{
		Scheme:           scheme,
		DefaultTransform: cache.TransformStripManagedFields(),
	})
	if err != nil {
		log.Error(err, "unable to create cache")
		os.Exit(1)
	}
	ctx := ctrl.SetupSignalHandler()
	hub := ui.NewHub()
	if err := ui.Watch(ctx, c, hub, cfg.Research.Enabled(), cfg.ChatEnabled(), len(cfg.Jobs.Clients) > 0); err != nil {
		log.Error(err, "unable to watch resources")
		os.Exit(1)
	}
	go func() {
		if err := c.Start(ctx); err != nil {
			log.Error(err, "cache failed")
			os.Exit(1)
		}
	}()
	var synced atomic.Bool
	go func() { synced.Store(c.WaitForCacheSync(ctx)) }()

	srv, err := ui.NewServer(cfg, c, hub, web.App(), log)
	if err != nil {
		log.Error(err, "unable to create server")
		os.Exit(1)
	}
	// Live transcripts read the agent pods' logs (the chart grants pods/log
	// in the agent namespaces).
	clientset, err := kubernetes.NewForConfig(ctrl.GetConfigOrDie())
	if err != nil {
		log.Error(err, "unable to create a Kubernetes client")
		os.Exit(1)
	}
	srv.SetLogSource(ui.PodLogs{Client: clientset})
	srv.SetHistoryRetention(historyRetention)
	srv.SetAbout(version, aiv1.NormalizeProject(selfProject))
	srv.SetLessonsOperatorProject(aiv1.NormalizeProject(lessonsOperatorProject))
	// One-off researches and plans are created and deleted directly, not
	// through the cache. Only with allowCreate or the Desk chat (plans): the
	// chart grants create/delete then.
	if (cfg.Research.Enabled() && cfg.Research.AllowCreate) || cfg.ChatEnabled() {
		writer, err := client.New(ctrl.GetConfigOrDie(), client.Options{Scheme: scheme})
		if err != nil {
			log.Error(err, "unable to create the writer client")
			os.Exit(1)
		}
		srv.SetResearchWriter(writer)
	}
	// Research reads the database as the reader (the operator migrates it).
	// It connects in the background, so the factory does not wait for it.
	if cfg.Research.Enabled() {
		go srv.ConnectResearch(ctx, func(ctx context.Context) (*store.Store, error) {
			return store.Open(ctx, cfg.ResearchLogin())
		})
	}
	// Desk chat inserts use the chat writer login (row-level insert of user
	// rows only). Same database host as the reader.
	// The push sender waits for the cache and the database; without a
	// database every cycle is a no-op (push is off).
	go srv.RunPushSender(ctx, synced.Load)
	if cfg.ChatEnabled() {
		go srv.ConnectChat(ctx, func(ctx context.Context) (*store.Store, error) {
			return store.Open(ctx, cfg.ChatLogin())
		})
	}

	probes := http.NewServeMux()
	probes.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	probes.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !synced.Load() {
			http.Error(w, "cache not synced", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	servers := []*http.Server{
		// No write timeout: the event stream stays open. Its requests end
		// with ctx, so they do not hold up the shutdown.
		{
			Addr: bindAddr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
			BaseContext: func(net.Listener) context.Context { return ctx },
		},
		{Addr: probeAddr, Handler: probes, ReadHeaderTimeout: 10 * time.Second},
	}
	for _, s := range servers {
		go func() {
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error(err, "server failed", "address", s.Addr)
				os.Exit(1)
			}
		}()
	}
	log.Info("ai-operator UI starting", "version", version)
	log.Info("serving", "address", bindAddr, "auth", cfg.Auth.Mode, "externalURL", cfg.ExternalURL)
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(shutdown)
	}
}
