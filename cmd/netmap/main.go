// Command netmap serves the netmap web interface from a single executable.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/praetorianer777/netmap/internal/api"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/bpftool"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/store"
	"github.com/praetorianer777/netmap/internal/types"
	"github.com/praetorianer777/netmap/web"
)

// defaultListen is loopback so that a fresh install is not reachable from
// the network until the operator asks for it.
const defaultListen = "127.0.0.1:8080"

const shutdownTimeout = 10 * time.Second

const (
	defaultTypesDir = "./types"
	typesDirEnv     = "NETMAP_TYPES_DIR"
	defaultDataDir  = "./data"
	dataDirEnv      = "NETMAP_DATA_DIR"
)

type config struct {
	listen   string
	typesDir string
	// typesDirSet is true when the operator named the type folder by flag
	// or environment, so that a missing folder is a mistake rather than a
	// fresh install.
	typesDirSet bool
	dataDir     string
	showVersion bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "netmap:", err)
		os.Exit(1)
	}
}

func parseFlags(args []string, out io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("netmap", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&cfg.listen, "listen", defaultListen, "address to serve the web interface on")
	fs.StringVar(&cfg.typesDir, "types-dir", "", "folder of user type definitions, reloaded on change (default $"+typesDirEnv+", else "+defaultTypesDir+")")
	fs.StringVar(&cfg.dataDir, "data-dir", "", "folder the graph and its history are kept in, created if missing (default $"+dataDirEnv+", else "+defaultDataDir+")")
	fs.BoolVar(&cfg.showVersion, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "types-dir" {
			cfg.typesDirSet = true
		}
	})
	if !cfg.typesDirSet {
		cfg.typesDir = os.Getenv(typesDirEnv)
		cfg.typesDirSet = cfg.typesDir != ""
	}
	if !cfg.typesDirSet {
		cfg.typesDir = defaultTypesDir
	}
	if cfg.dataDir == "" {
		cfg.dataDir = os.Getenv(dataDirEnv)
	}
	if cfg.dataDir == "" {
		cfg.dataDir = defaultDataDir
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return cfg, nil
}

// newServer serves the web interface, the API under /api/ and /healthz.
// The API serves the graph and node positions of st, saves the graph after
// each confirmed import and the positions after each change to them.
func newServer(live *types.Live, st *store.Store) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", web.Handler())
	apiHandler := api.NewForGraph(st.Graph(), live, importer.Default(), st.Sync)
	stored := st.Positions()
	initial := make(map[graph.ID]api.Position, len(stored))
	for id, p := range stored {
		initial[id] = api.Position(p)
	}
	apiHandler.KeepPositions(initial, func(m map[graph.ID]api.Position) error {
		out := make(map[graph.ID]store.Position, len(m))
		for id, p := range m {
			out[id] = store.Position(p)
		}
		return st.SavePositions(out)
	})
	// ServeMux refuses a method-less "/api/" next to "GET /", so the API is
	// mounted once per method it may answer.
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		mux.Handle(m+" /api/", apiHandler)
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "ok\n")
	})
	return mux
}

// run serves until ctx is cancelled, then shuts the server down gracefully.
func run(ctx context.Context, args []string, out io.Writer) error {
	cfg, err := parseFlags(args, out)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if cfg.showVersion {
		_, err := fmt.Fprintln(stdout, versionString())
		return err
	}
	live, err := openTypes(cfg)
	if err != nil {
		return err
	}
	out = &lockedWriter{w: out}
	var warnings []string
	st, err := store.Open(cfg.dataDir, live, func(msg string) { warnings = append(warnings, msg) })
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			fmt.Fprintln(out, "netmap:", err)
		}
	}()
	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: newServer(live, st), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(out, "netmap listening on http://%s\n", ln.Addr())
	r := live.Registry()
	fmt.Fprintf(out, "netmap: %d types, watching %s\n", len(r.NodeTypes())+len(r.LinkTypes()), cfg.typesDir)
	fmt.Fprintf(out, "netmap: history in %s\n", st.Path())
	for _, w := range warnings {
		fmt.Fprintln(out, "netmap:", w)
	}

	watchCtx, stopWatch := context.WithCancel(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		watchTypes(watchCtx, live, cfg.typesDir, types.DefaultPollInterval, out)
	}()
	defer func() {
		stopWatch()
		<-watched
	}()

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func openTypes(cfg config) (*types.Live, error) {
	if cfg.typesDirSet {
		if _, err := os.Stat(cfg.typesDir); err != nil {
			return nil, fmt.Errorf("type folder: %w", err)
		}
	}
	live, err := types.OpenDir(cfg.typesDir)
	if err != nil {
		return nil, fmt.Errorf("type folder %s: %w", cfg.typesDir, err)
	}
	return live, nil
}

func watchTypes(ctx context.Context, live *types.Live, dir string, interval time.Duration, out io.Writer) {
	live.Watch(ctx, types.WatchOptions{
		Interval: interval,
		OnReload: func(c types.Change) {
			fmt.Fprintf(out, "netmap: types reloaded from %s: %v\n", dir, c)
		},
		OnError: func(err error) {
			fmt.Fprintf(out, "netmap: types in %s not reloaded, previous types stay in use: %v\n", dir, err)
		},
	})
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
