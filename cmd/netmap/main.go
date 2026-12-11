// Command netmap serves the netmap web interface from a single executable.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/praetorianer777/netmap/internal/api"
	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/bpftool"
	_ "github.com/praetorianer777/netmap/internal/importer/ifupdown"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/kubectl"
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
	tlsCert     string
	tlsKey      string
	showVersion bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if len(os.Args) > 1 && os.Args[1] == "user" {
		err = runUser(os.Args[2:], os.Stdin, os.Stderr)
	} else {
		err = run(ctx, os.Args[1:], os.Stderr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "netmap:", err)
		os.Exit(1)
	}
}

func parseFlags(args []string, out io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("netmap", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&cfg.listen, "listen", defaultListen, "address to serve the web interface on (empty means the default)")
	fs.StringVar(&cfg.typesDir, "types-dir", "", "folder of user type definitions, reloaded on change (default $"+typesDirEnv+", else "+defaultTypesDir+")")
	fs.StringVar(&cfg.dataDir, "data-dir", "", "folder the graph and its history are kept in, created if missing (default $"+dataDirEnv+", else "+defaultDataDir+")")
	fs.StringVar(&cfg.tlsCert, "tls-cert", "", "PEM certificate file, chain included; with --tls-key netmap serves HTTPS only")
	fs.StringVar(&cfg.tlsKey, "tls-key", "", "PEM private key file of --tls-cert")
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
	if cfg.listen == "" {
		cfg.listen = defaultListen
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
	if (cfg.tlsCert == "") != (cfg.tlsKey == "") {
		return config{}, errors.New("--tls-cert and --tls-key go together")
	}
	return cfg, nil
}

// newServer serves the web interface, the API under /api/ and /healthz.
// The API serves the graph and node positions of st, saves the graph after
// each confirmed import and the positions after each change to them. When
// signIn is not nil, the API answers only requests signed in with it; the
// web interface's files and /healthz hold nothing of the graph and answer
// everyone, so that a browser can load the sign-in form. A nil signIn
// means netmap listens on the local machine only, and the API then refuses
// changes addressed to any host but the local machine.
func newServer(live *types.Live, st *store.Store, signIn *auth.Auth) http.Handler {
	h, _ := newServerAPI(live, st, signIn)
	return h
}

// newServerAPI is newServer that also returns the API it serves.
func newServerAPI(live *types.Live, st *store.Store, signIn *auth.Auth) (http.Handler, *api.Server) {
	mux := http.NewServeMux()
	mux.Handle("GET /", web.Handler())
	apiHandler := api.NewForGraph(st.Graph(), live, importer.Default(), st.Sync)
	if signIn != nil {
		apiHandler.RequireSignIn(signIn)
	} else {
		apiHandler.OnlyLocalHosts()
	}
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
	return mux, apiHandler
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
	var tlsConfig *tls.Config
	if cfg.tlsCert != "" {
		cert, err := tls.LoadX509KeyPair(cfg.tlsCert, cfg.tlsKey)
		if err != nil {
			return fmt.Errorf("TLS certificate: %w", err)
		}
		tlsConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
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
	signIn, err := signInFor(ln.Addr(), cfg.dataDir)
	if err != nil {
		ln.Close()
		return err
	}
	handler, apiServer := newServerAPI(live, st, signIn)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: tlsConfig}
	scheme := "http"
	if tlsConfig != nil {
		scheme = "https"
	}
	fmt.Fprintf(out, "netmap listening on %s://%s\n", scheme, ln.Addr())
	if signIn != nil {
		fmt.Fprintf(out, "netmap: other machines can reach %s; sign-in required, users in %s\n", ln.Addr(), filepath.Join(cfg.dataDir, auth.UsersFileName))
	}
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
		watchTypes(watchCtx, live, cfg.typesDir, types.DefaultPollInterval, apiServer.UndefinedTypes, out)
	}()
	defer func() {
		stopWatch()
		<-watched
	}()

	served := make(chan error, 1)
	go func() {
		if tlsConfig != nil {
			served <- srv.ServeTLS(ln, "", "")
		} else {
			served <- srv.Serve(ln)
		}
	}()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// signInFor returns nil when addr is loopback and the sign-in for the
// users in dataDir otherwise. It refuses an address other machines can
// reach while there is no user to sign in with.
func signInFor(addr net.Addr, dataDir string) (*auth.Auth, error) {
	if isLoopback(addr) {
		return nil, nil
	}
	n, err := auth.CountUsers(dataDir)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("listening on %s lets other machines reach netmap, which then requires signing in, but %s holds no user; add one with: netmap user add --data-dir %s <name>", addr, dataDir, dataDir)
	}
	return auth.New(dataDir), nil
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

// watchTypes reloads the types of live from dir and reports each reload to
// out, together with every element of the graph whose type the reloaded
// types no longer define, as undefined returns them.
func watchTypes(ctx context.Context, live *types.Live, dir string, interval time.Duration, undefined func() ([]graph.Node, []graph.Link), out io.Writer) {
	live.Watch(ctx, types.WatchOptions{
		Interval: interval,
		OnReload: func(c types.Change) {
			fmt.Fprintf(out, "netmap: types reloaded from %s: %v\n", dir, c)
			nodes, links := undefined()
			for _, n := range nodes {
				fmt.Fprintf(out, "netmap: node %q has type %q, which is no longer defined\n", n.ID, n.Type)
			}
			for _, l := range links {
				fmt.Fprintf(out, "netmap: link %q has type %q, which is no longer defined\n", l.ID, l.Type)
			}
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
