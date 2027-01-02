package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1
	ExitAuth  = 2
)

type globalFlags struct {
	profile string
	url     string
	token   string
	json    bool
	help    bool
}

// env bundles the per-invocation state handed to every command.
type env struct {
	g      *globalFlags
	cfg    *Config
	out    io.Writer
	errOut io.Writer
	client *Client
}

type command struct {
	name    string
	summary string
	usage   string
	run     func(e *env, args []string) error
}

// Execute runs the client CLI and returns a process exit code.
func Execute(args []string, out, errOut io.Writer) int {
	g, rest, err := parseGlobal(args)
	if err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return ExitError
	}
	if len(rest) == 0 || rest[0] == "help" {
		if len(rest) > 1 {
			if c, ok := findCommand(rest[1]); ok {
				fmt.Fprint(out, c.usage)
				return ExitOK
			}
		}
		printRootHelp(out)
		return ExitOK
	}
	if rest[0] == "version" || rest[0] == "--version" {
		fmt.Fprintf(out, "gopod %s\n", Version)
		return ExitOK
	}
	cmd, ok := findCommand(rest[0])
	if !ok {
		fmt.Fprintf(errOut, "error: unknown command %q\n\n", rest[0])
		printRootHelp(errOut)
		return ExitError
	}
	if g.help || hasHelpFlag(rest[1:]) {
		fmt.Fprint(out, cmd.usage)
		return ExitOK
	}
	cfg, cfgErr := LoadConfig()
	if cfgErr != nil {
		fmt.Fprintln(errOut, "warning: could not read config:", cfgErr)
	}
	url, token := resolveConnection(g, cfg)
	e := &env{g: g, cfg: cfg, out: out, errOut: errOut, client: NewClient(url, token)}
	if err := cmd.run(e, rest[1:]); err != nil {
		fmt.Fprintln(errOut, "error:", err)
		if IsAuthError(err) {
			return ExitAuth
		}
		return ExitError
	}
	return ExitOK
}

// parseGlobal extracts global flags from anywhere in args.
func parseGlobal(args []string) (*globalFlags, []string, error) {
	g := &globalFlags{}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		needVal := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("flag %s requires a value", name)
			}
			i++
			return args[i], nil
		}
		switch name {
		case "--json":
			g.json = true
		case "--profile":
			v, err := needVal()
			if err != nil {
				return nil, nil, err
			}
			g.profile = v
		case "--url":
			v, err := needVal()
			if err != nil {
				return nil, nil, err
			}
			g.url = v
		case "--token":
			v, err := needVal()
			if err != nil {
				return nil, nil, err
			}
			g.token = v
		case "-h", "--help":
			g.help = true
		default:
			rest = append(rest, a)
		}
	}
	return g, rest, nil
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

// emit prints a result in JSON or human form.
func (e *env) emit(v any) {
	if e.g.json {
		printJSON(e.out, v)
		return
	}
	printHuman(e.out, v)
}

func (e *env) action(name string, args map[string]any) error {
	res, err := e.client.Action(name, args)
	if err != nil {
		return err
	}
	e.emit(res)
	return nil
}

// subFlags parses command-local flags; positional arguments are returned.
func subFlags(name string, args []string, define func(fs *flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	define(fs)
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") {
				f := fs.Lookup(strings.TrimLeft(a, "-"))
				if f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return append(pos, fs.Args()...), nil
}

func requireArgs(pos []string, n int, usage string) error {
	if len(pos) < n {
		return fmt.Errorf("missing arguments\nusage: %s", usage)
	}
	return nil
}

func sub(pos []string) (string, []string) {
	if len(pos) == 0 {
		return "", nil
	}
	return pos[0], pos[1:]
}

var commands []command

func findCommand(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

func printRootHelp(w io.Writer) {
	fmt.Fprint(w, `gopod — GOPOD control plane server and API client

Usage:
  gopod [serve] [server flags]      Run the GOPOD server (default with no arguments)
  gopod <command> [args] [flags]    Talk to a GOPOD server over HTTP(S) with a scoped API token

Commands:
`)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-14s %s\n", c.name, c.summary)
	}
	fmt.Fprint(w, `
Global flags:
  --url <url>        GOPOD server URL (env GOPOD_URL)
  --token <gp_...>   Scoped API token (env GOPOD_TOKEN)
  --profile <name>   Config profile for multi-server setups (env GOPOD_PROFILE)
  --json             Print raw JSON (stable for scripts and AI agents)
  -h, --help         Show help for any command

Exit codes: 0 success, 1 error, 2 authentication or permission failure.

Examples:
  gopod login --url https://gopod.example.com --token gp_xxx
  gopod services list --project shop
  gopod services deploy shop-api-1a2b3c
  gopod logs shop-api-1a2b3c --tail 100 --follow
  gopod --json projects list

Run "gopod <command> --help" for details.
`)
}

func init() {
	commands = []command{
		{name: "login", summary: "Save server URL and API token to a profile", usage: usageLogin, run: runLogin},
		{name: "logout", summary: "Remove stored credentials for a profile", usage: usageLogout, run: runLogout},
		{name: "whoami", summary: "Show the authenticated user, token mode, and scope", usage: usageWhoami, run: runWhoami},
		{name: "status", summary: "Show server health and Podman socket status", usage: usageStatus, run: runStatus},
		{name: "projects", summary: "List, inspect, create, or delete projects", usage: usageProjects, run: runProjects},
		{name: "services", summary: "Manage services and their lifecycle", usage: usageServices, run: runServices},
		{name: "deployments", summary: "List deployments and read deployment logs", usage: usageDeployments, run: runDeployments},
		{name: "logs", summary: "Read container output or systemd journal of a service", usage: usageLogs, run: runLogs},
		{name: "env", summary: "List, set, remove, or reveal environment variables", usage: usageEnv, run: runEnv},
		{name: "quadlet", summary: "Preview, validate, promote, demote, or reload Quadlet units", usage: usageQuadlet, run: runQuadlet},
		{name: "domains", summary: "Manage ingress domains and DNS validation", usage: usageDomains, run: runDomains},
		{name: "dns", summary: "Manage vendor-agnostic DNS providers", usage: usageDNS, run: runDNS},
		{name: "git-providers", summary: "List, test, and browse Git provider repositories", usage: usageGitProviders, run: runGitProviders},
		{name: "caddy", summary: "Inspect or update Caddy configuration", usage: usageCaddy, run: runCaddy},
		{name: "backups", summary: "Manage volume/DB backups, S3 destinations, and schedules", usage: usageBackups, run: runBackups},
		{name: "gc", summary: "Preview or run storage garbage collection", usage: usageGC, run: runGC},
		{name: "runtime", summary: "Inspect or control Podman runtime resources", usage: usageRuntime, run: runRuntime},
		{name: "monitoring", summary: "Query host, service, or disk monitoring metrics", usage: usageMonitoring, run: runMonitoring},
		{name: "repo", summary: "Read GitHub repositories through configured GitHub Apps", usage: usageRepo, run: runRepo},
		{name: "pod", summary: "Attach or detach services from Podman pods", usage: usagePod, run: runPod},
		{name: "templates", summary: "List, import, preview, deploy, and manage service templates", usage: usageTemplates, run: runTemplates},
		{name: "traffic", summary: "Query reverse proxy traffic metrics and access logs", usage: usageTraffic, run: runTraffic},
		{name: "overview", summary: "Show compact cluster overview and active incidents", usage: usageOverview, run: runOverview},
		{name: "batch", summary: "Inspect or run lifecycle actions across multiple services", usage: usageBatch, run: runBatch},
		{name: "credentials", summary: "List, create, rotate, or delete credentials", usage: usageCredentials, run: runCredentials},
		{name: "notifications", summary: "Manage notification channels", usage: usageNotifications, run: runNotifications},
		{name: "mfa", summary: "Check or reset user TOTP two-factor authentication", usage: usageMFA, run: runMFA},
		{name: "invite", summary: "List, create, or revoke user invitation links", usage: usageInvite, run: runInvite},
		{name: "reset-password", summary: "Reset a user password locally on the host (no API token required)", usage: usageResetPassword, run: runResetPassword},
		{name: "audit", summary: "Query audit and activity logs", usage: usageAudit, run: runAudit},
		{name: "actions", summary: "List actions available to the current token", usage: usageActions, run: runActions},
	}
}

const usageLogin = `Usage: gopod login --url <server> --token <gp_...> [--profile name]

Validates the token against the server and stores it in
~/.config/gopod/config.json (file mode 0600).

Examples:
  gopod login --url https://gopod.example.com --token gp_xxx
  gopod login --url http://192.0.2.10:8085 --token gp_xxx --profile lab
`

func runLogin(e *env, _ []string) error {
	url, token := resolveConnection(e.g, &Config{Profiles: map[string]Profile{}})
	if url == "" || token == "" {
		return errors.New("both --url and --token are required")
	}
	if !strings.HasPrefix(token, "gp_") {
		return errors.New("token must be a scoped GOPOD API token starting with gp_")
	}
	c := NewClient(url, token)
	var who map[string]any
	if err := c.Do(http.MethodGet, "/api/auth/whoami", nil, &who); err != nil {
		return err
	}
	name := resolveProfileName(e.g.profile, e.cfg)
	e.cfg.Profiles[name] = Profile{URL: url, Token: token}
	e.cfg.CurrentProfile = name
	if err := SaveConfig(e.cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	if e.g.json {
		printJSON(e.out, map[string]any{"profile": name, "url": url, "whoami": who})
		return nil
	}
	path, _ := ConfigPath()
	fmt.Fprintf(e.out, "Logged in to %s (profile %q). Credentials saved to %s\n", url, name, path)
	return nil
}

const usageLogout = `Usage: gopod logout [--profile name]

Removes stored credentials for the profile. The token itself stays valid until
revoked in Settings → API Tokens & MCP.
`

func runLogout(e *env, _ []string) error {
	name := resolveProfileName(e.g.profile, e.cfg)
	if _, ok := e.cfg.Profiles[name]; !ok {
		fmt.Fprintf(e.out, "Profile %q is not logged in.\n", name)
		return nil
	}
	delete(e.cfg.Profiles, name)
	if e.cfg.CurrentProfile == name {
		e.cfg.CurrentProfile = ""
	}
	if err := SaveConfig(e.cfg); err != nil {
		return err
	}
	fmt.Fprintf(e.out, "Logged out of profile %q.\n", name)
	return nil
}

const usageWhoami = `Usage: gopod whoami

Shows the user owning the token, the token mode (preset), effective
permissions, and project scope.
`

func runWhoami(e *env, _ []string) error {
	var who map[string]any
	if err := e.client.Do(http.MethodGet, "/api/auth/whoami", nil, &who); err != nil {
		return err
	}
	if e.g.json {
		printJSON(e.out, who)
		return nil
	}
	user, _ := who["user"].(map[string]any)
	tok, _ := who["token"].(map[string]any)
	fmt.Fprintf(e.out, "Server:  %s\n", e.client.BaseURL)
	fmt.Fprintf(e.out, "User:    %s <%s>\n", scalar(user["name"]), scalar(user["email"]))
	if tok != nil {
		fmt.Fprintf(e.out, "Token:   %s (%s…)\n", scalar(tok["name"]), scalar(tok["prefix"]))
		fmt.Fprintf(e.out, "Mode:    %s\n", scalar(tok["preset"]))
		scope := scalar(tok["projectScope"])
		if scope == "-" {
			scope = "all projects"
		}
		fmt.Fprintf(e.out, "Scope:   %s\n", scope)
	}
	if perms, ok := who["effectivePermissions"].(map[string]any); ok {
		var granted []string
		for _, k := range []string{"canViewMonitoring", "canViewActivity", "canAccessRuntime", "canDeployServices", "canControlRuntime", "canManageDomains", "canManageBackups", "canCreateProjects", "canDeleteProjects", "canCreateServices", "canDeleteServices", "canRevealSecrets"} {
			if b, _ := perms[k].(bool); b {
				granted = append(granted, k)
			}
		}
		fmt.Fprintf(e.out, "Grants:  %s\n", strings.Join(granted, ", "))
	}
	return nil
}

const usageStatus = `Usage: gopod status

Shows control-plane health, version, and Podman socket state.
`

func runStatus(e *env, _ []string) error {
	return e.action("system_health", nil)
}
