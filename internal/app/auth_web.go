package app

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"xiaomi-home-cli/internal/miot"
)

func runAuth(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", miot.DefaultConfigPath(), "config file")
	region := fs.String("region", "", "cloud region: cn/de/i2/ru/sg/us")
	redirectURI := fs.String("redirect-uri", "", "redirect URI override; defaults to the configured Xiaomi-accepted redirect URI")
	useMijiaTech := fs.Bool("use-mijia-tech", false, "use Xiaomi's hosted redirect page instead of the local callback server")
	skipConfirm := fs.Bool("skip-confirm", false, "ask Xiaomi to skip consent screen when possible")
	listenAddr := fs.String("listen", "", "override local HTTP callback listen address when serving a local redirect URI")
	noBrowser := fs.Bool("no-browser", false, "do not try to open the authorization URL in a browser")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	if *useMijiaTech && strings.TrimSpace(*redirectURI) != "" {
		fmt.Fprintln(stderr, "auth: --use-mijia-tech and --redirect-uri cannot be used together")
		return 2
	}
	regionExplicit := strings.TrimSpace(*region) != ""

	effectiveRedirectURI := strings.TrimSpace(*redirectURI)
	if *useMijiaTech {
		effectiveRedirectURI = miot.MijiaTechRedirect
	}
	if effectiveRedirectURI == "" {
		effectiveRedirectURI = miot.DefaultRedirectURI
	}

	cfg, client, err := loadClient(*cfgPath, *region, effectiveRedirectURI)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	authURL, err := client.AuthURL(cfg.RedirectURI, *skipConfirm)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cfg.LastAuthState = client.State()
	if err := miot.SaveConfig(*cfgPath, cfg); err != nil {
		fmt.Fprintf(stderr, "save config: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "Open this Xiaomi authorization URL:")
	fmt.Fprintln(stdout, authURL)
	if *noBrowser {
		fmt.Fprintln(stdout, "Browser auto-open disabled. Click the link above.")
	} else if err := openBrowser(authURL); err != nil {
		fmt.Fprintln(stdout, "If your browser did not open automatically, click the link above.")
	} else {
		fmt.Fprintln(stdout, "If your browser did not open automatically, click the link above.")
	}

	type authResult struct {
		info   *miot.OAuthInfo
		source string
		err    error
	}

	resultCh := make(chan authResult, 1)
	deliverResult := func(res authResult) {
		select {
		case resultCh <- res:
		default:
		}
	}

	var finishMu sync.Mutex
	completed := false
	finishAuth := func(ctx context.Context, code, state string) (*miot.OAuthInfo, error) {
		finishMu.Lock()
		defer finishMu.Unlock()
		if completed {
			return nil, errors.New("authorization already completed")
		}
		info, err := exchangeCodeWithRegionFallback(ctx, cfg, *cfgPath, code, state, regionExplicit)
		if err != nil {
			return nil, err
		}
		completed = true
		return info, nil
	}

	spec := callbackSpecFromRedirectURI(cfg.RedirectURI)

	var listener net.Listener
	var server *http.Server
	if spec.canServeHTTP {
		bindAddr := spec.listenAddr
		if strings.TrimSpace(*listenAddr) != "" {
			bindAddr = strings.TrimSpace(*listenAddr)
		}
		listener, err = net.Listen("tcp", bindAddr)
		if err != nil {
			fmt.Fprintf(stderr, "auth: local callback server disabled: %v\n", err)
		} else {
			defer listener.Close()
			mux := http.NewServeMux()
			mux.HandleFunc(spec.path, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
				if oauthErr := strings.TrimSpace(r.URL.Query().Get("error")); oauthErr != "" {
					http.Error(w, oauthErr, http.StatusBadRequest)
					return
				}
				code := strings.TrimSpace(r.URL.Query().Get("code"))
				state := strings.TrimSpace(r.URL.Query().Get("state"))
				if code == "" || state == "" {
					http.Error(w, "missing code/state", http.StatusBadRequest)
					return
				}
				ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
				defer cancel()
				info, err := finishAuth(ctx, code, state)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = io.WriteString(w, "<!doctype html><html><body><p>Authorized as <strong>"+htmlEscape(info.UserInfo.Nickname)+"</strong>. Return to the terminal.</p></body></html>")
				deliverResult(authResult{info: info, source: "callback"})
			})

			server = &http.Server{
				Handler:           mux,
				ReadHeaderTimeout: 5 * time.Second,
			}
			go func() {
				err := server.Serve(listener)
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					deliverResult(authResult{err: err})
				}
			}()
		}
	}

	if listener != nil {
		fmt.Fprintf(stdout, "Waiting for callback on %s\n", cfg.RedirectURI)
		fmt.Fprintln(stdout, "If the browser does not redirect back here, paste the full callback URL below and press Enter.")
	} else {
		fmt.Fprintf(stdout, "Using redirect %s\n", cfg.RedirectURI)
		fmt.Fprintln(stdout, "Copy the full callback URL from the browser and paste it below.")
	}
	fmt.Fprint(stdout, "callback> ")

	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				fmt.Fprint(stdout, "callback> ")
				continue
			}
			code, state, err := resolveAuthInput(line, "", "")
			if err != nil {
				fmt.Fprintf(stderr, "auth: %v\n", err)
				fmt.Fprint(stdout, "callback> ")
				continue
			}
			if state == "" {
				state = cfg.LastAuthState
			}
			if code == "" || state == "" {
				fmt.Fprintln(stderr, "auth: missing code/state")
				fmt.Fprint(stdout, "callback> ")
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			info, err := finishAuth(ctx, code, state)
			cancel()
			if err != nil {
				if err.Error() == "authorization already completed" {
					return
				}
				fmt.Fprintf(stderr, "auth: %v\n", err)
				fmt.Fprint(stdout, "callback> ")
				continue
			}
			deliverResult(authResult{info: info, source: "stdin"})
			return
		}
		if err := scanner.Err(); err != nil {
			deliverResult(authResult{err: err})
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case res := <-resultCh:
		if server != nil {
			_ = server.Shutdown(context.Background())
		}
		if res.err != nil {
			fmt.Fprintln(stderr, res.err)
			return 1
		}
		fmt.Fprintln(stdout)
		fmt.Fprintf(stdout, "authorized: %s (%s)\n", res.info.UserInfo.Nickname, res.info.UserInfo.UID)
		fmt.Fprintf(stdout, "region=%s\n", cfg.Region)
		fmt.Fprintf(stdout, "redirect_uri=%s\n", cfg.RedirectURI)
		fmt.Fprintf(stdout, "source=%s\n", res.source)
		return 0
	case sig := <-sigCh:
		if server != nil {
			_ = server.Shutdown(context.Background())
		}
		fmt.Fprintf(stderr, "auth interrupted: %v\n", sig)
		return 130
	}
}

func exchangeCodeWithRegionFallback(
	ctx context.Context,
	cfg *miot.Config,
	cfgPath string,
	code string,
	state string,
	regionExplicit bool,
) (*miot.OAuthInfo, error) {
	client, err := miot.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	info, err := client.ExchangeCode(ctx, cfg.RedirectURI, code, state)
	if err == nil {
		cfg.LastAuthState = state
		cfg.OAuth = info
		if saveErr := miot.SaveConfig(cfgPath, cfg); saveErr != nil {
			return nil, fmt.Errorf("save config: %w", saveErr)
		}
		return info, nil
	}
	if regionExplicit || !miot.IsPassportValidateTokenError(err) {
		return nil, err
	}

	originalRegion := cfg.Region
	for _, region := range miot.SupportedRegions() {
		if region == originalRegion {
			continue
		}
		if os.Getenv("XIAOMI_HOME_DEBUG_AUTH") == "1" {
			fmt.Fprintf(os.Stderr, "xiaomi-home-cli auth debug: retrying token exchange with region=%s\n", region)
		}
		candidate := *cfg
		candidate.Region = region
		candidateClient, candidateErr := miot.NewClient(&candidate)
		if candidateErr != nil {
			continue
		}
		info, candidateErr = candidateClient.ExchangeCode(ctx, candidate.RedirectURI, code, state)
		if candidateErr != nil {
			if miot.IsPassportValidateTokenError(candidateErr) {
				continue
			}
			return nil, candidateErr
		}
		cfg.Region = region
		cfg.LastAuthState = state
		cfg.OAuth = info
		if saveErr := miot.SaveConfig(cfgPath, cfg); saveErr != nil {
			return nil, fmt.Errorf("save config: %w", saveErr)
		}
		return info, nil
	}

	return nil, err
}

type callbackSpec struct {
	listenAddr   string
	path         string
	canServeHTTP bool
}

func callbackSpecFromRedirectURI(raw string) callbackSpec {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return callbackSpec{}
	}
	if parsed.Scheme != "http" {
		return callbackSpec{}
	}
	host := parsed.Hostname()
	if host != "127.0.0.1" && host != "localhost" {
		return callbackSpec{}
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	return callbackSpec{
		listenAddr:   parsed.Host,
		path:         path,
		canServeHTTP: true,
	}
}

func openBrowser(target string) error {
	commands := [][]string{}
	if browser := strings.TrimSpace(os.Getenv("BROWSER")); browser != "" {
		commands = append(commands, []string{browser, target})
	}
	commands = append(commands,
		[]string{"xdg-open", target},
		[]string{"open", target},
	)
	var firstErr error
	for _, cmd := range commands {
		if len(cmd) == 0 {
			continue
		}
		command := exec.Command(cmd[0], cmd[1:]...)
		if err := command.Start(); err == nil {
			return nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("no browser opener available")
	}
	return firstErr
}

func htmlEscape(v string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	)
	return replacer.Replace(v)
}
