// Command homedash is a self-hosted dashboard with a visual editor.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/logging"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/render"
	"github.com/master2sid2/homedash/internal/secret"
	"github.com/master2sid2/homedash/internal/server"
	"github.com/master2sid2/homedash/internal/source"
	"github.com/master2sid2/homedash/internal/store"
	"github.com/master2sid2/homedash/internal/version"
	"github.com/master2sid2/homedash/modules"
	"github.com/master2sid2/homedash/web"
)

const usage = `homedash - a dashboard you build in the browser

Usage:
  homedash [serve] [flags]        run the server
  homedash token create -name N [-scope read|write]
  homedash token list
  homedash token revoke -id N     manage API tokens
  homedash export [-secrets] [-file F]
                                  write the whole board as YAML
  homedash import -file F [-replace]
                                  apply such a file; -replace deletes other pages
  homedash secrets reset          forget all stored passwords when their key is lost
  homedash healthcheck            exit 0 when the local server is healthy
  homedash version

The environment variable HOMEDASH_SECRET_KEY (at least 32 characters) encrypts the
stored passwords instead of a key file.

Flags (each one can be set by the environment variable in brackets):
`

// secretKeyEnv is not a flag: the process list shows those.
const secretKeyEnv = "HOMEDASH_SECRET_KEY"

type config struct {
	listen, dataDir, staticDir, allowedHosts      string
	provisionDir, keyFile                         string
	logFile, logLevel, logFormat, access, accessF string
	trustProxy, readOnly                          bool
}

func envName(name string) string {
	return "HOMEDASH_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func flags(c *config) (*flag.FlagSet, *error) {
	f := flag.NewFlagSet("homedash", flag.ContinueOnError)
	envErr := new(error)
	str := func(p *string, name, def, help string) {
		f.StringVar(p, name, cmp.Or(os.Getenv(envName(name)), def), help+" [$"+envName(name)+"]")
	}
	boolean := func(p *bool, name, help string) {
		def := false
		if v := os.Getenv(envName(name)); v != "" {
			var err error
			if def, err = strconv.ParseBool(v); err != nil {
				*envErr = fmt.Errorf("%s: %q is not true or false", envName(name), v)
			}
		}
		f.BoolVar(p, name, def, help+" [$"+envName(name)+"]")
	}
	str(&c.listen, "listen", ":8080", "address to listen on")
	str(&c.dataDir, "data-dir", "data", "directory of the database, widgets and plugins")
	str(&c.provisionDir, "provision-dir", "", "directory of configuration files that define pages, applied at start and on change")
	str(&c.keyFile, "secret-key-file", "", "file with the key that encrypts stored passwords; empty = secret.key in the data directory, created when missing")
	str(&c.allowedHosts, "allowed-hosts", "", "host names the board is opened by, comma separated; localhost and IP addresses always work, * allows any")
	boolean(&c.trustProxy, "trust-proxy", "take the client address from X-Forwarded-For")
	boolean(&c.readOnly, "read-only", "forbid changes from the web page (API tokens still work)")
	str(&c.staticDir, "static-dir", "", "serve the UI from this directory (development)")
	str(&c.logFile, "log-file", "stderr", "application log: stdout, stderr, off or a file")
	str(&c.logLevel, "log-level", "info", "debug, info, warn or error")
	str(&c.logFormat, "log-format", "text", "text or json")
	str(&c.access, "access-log", "stdout", "access log: stdout, stderr, off or a file")
	str(&c.accessF, "access-log-format", "text", "text or json")
	f.Usage = func() {
		fmt.Fprint(f.Output(), usage)
		f.PrintDefaults()
	}
	return f, envErr
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "homedash:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var c config
	f, envErr := flags(&c)
	switch cmd {
	case "version":
		fmt.Println(version.Get())
		return nil
	case "token":
		return tokenCmd(f, &c, args)
	case "secrets":
		if len(args) == 0 || args[0] != "reset" {
			return errors.New("secrets: want reset")
		}
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return store.ForgetSecrets(context.Background(), filepath.Join(c.dataDir, "homedash.db"))
	case "export", "import":
		return transferCmd(cmd, f, &c, args)
	case "serve", "healthcheck":
	default:
		f.Usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", f.Arg(0))
	}
	if *envErr != nil {
		return *envErr
	}
	if cmd == "healthcheck" {
		return healthcheck(c)
	}
	return serve(c)
}

func openStore(ctx context.Context, c *config) (*store.Store, error) {
	key := secret.Key{Text: strings.TrimSpace(os.Getenv(secretKeyEnv)), File: cmp.Or(c.keyFile, filepath.Join(c.dataDir, "secret.key"))}
	if key.Text != "" && c.keyFile != "" {
		return nil, fmt.Errorf("set either %s or -secret-key-file, not both", secretKeyEnv)
	}
	// Programs started later (ffmpeg, plugins) and provisioning files must not see it.
	if err := os.Unsetenv(secretKeyEnv); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.dataDir, 0o750); err != nil {
		return nil, err
	}
	return store.Open(ctx, filepath.Join(c.dataDir, "homedash.db"), key)
}

func tokenCmd(f *flag.FlagSet, c *config, args []string) error {
	if len(args) == 0 {
		return errors.New("token: want create, list or revoke")
	}
	name := f.String("name", "", "token name")
	scope := f.String("scope", store.ScopeWrite, "read or write")
	id := f.Int64("id", 0, "token id")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openStore(ctx, c)
	if err != nil {
		return err
	}
	defer st.Close()
	switch args[0] {
	case "create":
		_, secret, err := st.CreateToken(ctx, *name, *scope)
		if err != nil {
			return err
		}
		fmt.Println(secret)
		return nil
	case "list":
		list, err := st.Tokens(ctx)
		for _, t := range list {
			fmt.Printf("%d\t%s\t%s\t%s…\n", t.ID, t.Name, t.Scope, t.Prefix)
		}
		return err
	case "revoke":
		return st.DeleteToken(ctx, *id)
	}
	return fmt.Errorf("token: unknown command %q", args[0])
}

func transferCmd(cmd string, f *flag.FlagSet, c *config, args []string) error {
	file := f.String("file", "-", "file to read or write, - = standard input or output")
	secrets := f.Bool("secrets", false, "export: include passwords and keys as plain text")
	replace := f.Bool("replace", false, "import: delete the pages that are not in the file")
	if err := f.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openStore(ctx, c)
	if err != nil {
		return err
	}
	defer st.Close()
	reg, err := module.NewRegistry(modules.FS, c.dataDir)
	if err != nil {
		return err
	}
	svc := &server.Service{Store: st, Reg: reg, Hub: server.NewHub()}
	if cmd == "export" {
		b, err := svc.Export(ctx, *secrets)
		if err != nil {
			return err
		}
		if *file == "-" {
			_, err = os.Stdout.Write(b)
			return err
		}
		return os.WriteFile(*file, b, 0o600)
	}
	var b []byte
	if *file == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(*file)
	}
	if err != nil {
		return err
	}
	rep, err := svc.ImportFile(ctx, b, *replace)
	if err != nil {
		return err
	}
	fmt.Printf("pages created: %q, updated: %q, deleted: %q\n", rep.Created, rep.Updated, rep.Deleted)
	if len(rep.Missing) > 0 {
		fmt.Printf("secrets to enter again: %q\n", rep.Missing)
	}
	return nil
}

func healthcheck(c config) error {
	_, port, err := net.SplitHostPort(c.listen)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: HTTP %d", resp.StatusCode)
	}
	return nil
}

func serve(c config) error {
	outputs := logging.NewOutputs()
	defer outputs.Close()
	appOut, err := outputs.Open(c.logFile, logging.Stderr)
	if err != nil {
		return err
	}
	accessOut, err := outputs.Open(c.access, logging.Stdout)
	if err != nil {
		return err
	}
	logger, err := logging.NewAppLogger(appOut, c.logLevel, c.logFormat)
	if err != nil {
		return err
	}
	slog.SetDefault(logger)
	var access *logging.AccessLog
	if accessOut.Enabled() {
		if access, err = logging.NewAccessLog(accessOut, c.accessF); err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	st, err := openStore(ctx, &c)
	if err != nil {
		return err
	}
	defer st.Close()
	reg, err := module.NewRegistry(modules.FS, c.dataDir)
	if err != nil {
		return err
	}
	for _, p := range reg.Problems() {
		slog.Warn("module skipped", "file", p.File, "error", p.Error)
	}
	src := source.New(reg)
	defer src.Close()
	svc := &server.Service{Store: st, Reg: reg, Engine: render.New(reg, src), Hub: server.NewHub()}
	if err := svc.SealBackups(); err != nil {
		slog.Warn("encrypt old backups", "error", err)
	}
	if c.provisionDir != "" {
		if err := svc.Provision(ctx, c.provisionDir); err != nil {
			return fmt.Errorf("provisioning: %w", err)
		}
	}
	if err := firstPage(ctx, st); err != nil {
		return err
	}

	var static fs.FS
	if c.staticDir != "" {
		static = os.DirFS(c.staticDir)
	} else if static, err = fs.Sub(web.FS, "static"); err != nil {
		return err
	}
	var hosts []string
	for h := range strings.SplitSeq(c.allowedHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	h, err := server.New(server.Config{Service: svc, Static: static, IconDir: filepath.Join(c.dataDir, "icons"),
		AccessLog: access, TrustProxy: c.trustProxy, AllowedHosts: hosts, ReadOnly: c.readOnly})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", c.listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 150 * time.Second,
		IdleTimeout: 2 * time.Minute, ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelWarn)}
	srv.RegisterOnShutdown(h.Shutdown)

	go reg.Watch(ctx, 2*time.Second, svc.ModulesChanged)
	if c.provisionDir != "" {
		go svc.WatchProvision(ctx, c.provisionDir, 5*time.Second)
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			if err := outputs.Reopen(); err != nil {
				slog.Error("reopen logs", "error", err)
				continue
			}
			slog.Info("log files reopened")
		}
	}()
	slog.Info("started", "version", version.Get(), "listen", ln.Addr().String(), "data_dir", c.dataDir, "widgets", len(reg.Widgets()),
		"plugins", len(reg.Plugins()), "read_only", c.readOnly, "app_log", appOut.Name(), "access_log", accessOut.Name())

	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stop() // a second signal kills the process
	slog.Info("stopping")
	sctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// firstPage gives a new installation something to look at.
func firstPage(ctx context.Context, st *store.Store) error {
	pages, err := st.Pages(ctx)
	if err != nil || len(pages) > 0 {
		return err
	}
	p := defaultPage()
	if err := p.Validate(); err != nil {
		return err
	}
	_, err = st.CreatePage(ctx, p)
	return err
}

// defaultPage is a start page that works without any settings.
func defaultPage() board.Page {
	item := func(widget string, x, y, w, h int, align string, o map[string]any) board.Item {
		return board.Item{ID: board.NewID(), Widget: widget, X: x, Y: y, W: w, H: h, Style: board.ItemStyle{Align: align}, Options: o}
	}
	grid := board.DefaultGrid()
	grid.Rows = []string{"23px", "23px", "84px", "84px", "61px", "84px", "84px", "84px", "84px"}
	return board.Page{Title: "Home", Slug: "home", Icon: "ui:house", Grid: grid, Items: []board.Item{
		item("search", 0, 0, 12, 2, "center", map[string]any{}),
		item("calendar", 0, 2, 2, 3, "", map[string]any{}),
		item("clock", 2, 2, 6, 3, "center", map[string]any{}),
		item("weather", 8, 2, 4, 3, "", map[string]any{"city": "Berlin"}),
		item("feed", 0, 5, 12, 2, "", map[string]any{"url": "https://selfh.st/rss/"}),
	}}
}
