package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const usageMonitoring = `Usage: gopod monitoring [summary] [--scope host|service|storage_df] [--target id] [--range 1h]

Query host metrics, service metric history, or Podman disk usage.
`

func runMonitoring(e *env, args []string) error {
	var scope, target, rng string
	pos, err := subFlags("monitoring", args, func(fs *flag.FlagSet) {
		fs.StringVar(&scope, "scope", "host", "scope: host, service, or storage_df")
		fs.StringVar(&target, "target", "", "target service ID for scope=service")
		fs.StringVar(&rng, "range", "1h", "history range: 1h, 6h, 24h, 7d")
	})
	if err != nil {
		return err
	}
	verb, _ := sub(pos)
	if verb != "" && verb != "summary" {
		return fmt.Errorf("unknown monitoring subcommand %q", verb)
	}
	return e.action("monitoring_summary", map[string]any{"scope": scope, "targetId": target, "range": rng})
}

const usageCaddy = `Usage: gopod caddy <get|reload|set-custom> [args]

  get                          Show active and custom Caddyfile
  reload                       Reload Caddy
  set-custom [--file p | --content text | --clear]
                               Save custom Caddyfile snippet (--clear removes it)
`

func runCaddy(e *env, args []string) error {
	var file, content string
	var clear bool
	pos, err := subFlags("caddy", args, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "file", "", "read custom Caddyfile snippet from a local file or - for stdin")
		fs.StringVar(&content, "content", "", "inline custom Caddyfile snippet")
		fs.BoolVar(&clear, "clear", false, "clear the custom Caddyfile snippet")
	})
	if err != nil {
		return err
	}
	verb, _ := sub(pos)
	switch verb {
	case "", "get":
		return e.action("caddy_config", map[string]any{"action": "get"})
	case "reload":
		return e.action("caddy_config", map[string]any{"action": "reload"})
	case "set-custom", "set":
		body := content
		if clear {
			body = ""
		} else if file != "" {
			data, err := readInput(file)
			if err != nil {
				return err
			}
			body = data
		}
		return e.action("caddy_config", map[string]any{"action": "set_custom", "customCaddyfile": body})
	default:
		return fmt.Errorf("unknown caddy subcommand %q", verb)
	}
}

//nolint:gosec // usage text only, no credential material
const usageCredentials = `Usage: gopod credentials <subcommand> [args] [flags]

  list                                       List SSH keys, Git tokens, registries, secrets, GitHub Apps
  create <sshKey|gitToken|registry|secret> [flags]
  rotate <kind> <id> [flags]
  delete <kind> <id>

Flags:
  --name n --provider github|gitlab|gitea|custom --username u --url u --token t
  --secret-value v --driver file --public-key k --private-key k
  --public-key-file p --private-key-file p --secret-file p --token-file p
`

func runCredentials(e *env, args []string) error {
	var name, provider, username, rawURL, token, secretValue, driver, pubKey, privKey string
	var pubFile, privFile, secretFile, tokenFile string
	pos, err := subFlags("credentials", args, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "credential name")
		fs.StringVar(&provider, "provider", "", "Git provider")
		fs.StringVar(&username, "username", "", "username")
		fs.StringVar(&rawURL, "url", "", "registry URL")
		fs.StringVar(&token, "token", "", "Git or registry token")
		fs.StringVar(&secretValue, "secret-value", "", "Podman secret value")
		fs.StringVar(&driver, "driver", "", "Podman secret driver")
		fs.StringVar(&pubKey, "public-key", "", "SSH public key")
		fs.StringVar(&privKey, "private-key", "", "SSH private key PEM")
		fs.StringVar(&pubFile, "public-key-file", "", "read SSH public key from file")
		fs.StringVar(&privFile, "private-key-file", "", "read SSH private key from file")
		fs.StringVar(&secretFile, "secret-file", "", "read Podman secret value from file")
		fs.StringVar(&tokenFile, "token-file", "", "read token from file")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	load := func(path string, dst *string) error {
		if path == "" {
			return nil
		}
		data, err := readInput(path)
		if err != nil {
			return err
		}
		*dst = strings.TrimRight(data, "\n")
		return nil
	}
	if err := load(pubFile, &pubKey); err != nil {
		return err
	}
	if err := load(privFile, &privKey); err != nil {
		return err
	}
	if err := load(secretFile, &secretValue); err != nil {
		return err
	}
	if err := load(tokenFile, &token); err != nil {
		return err
	}
	switch verb {
	case "list", "ls", "":
		return e.action("credentials_list", nil)
	case "create", "add", "rotate", "delete", "rm":
		action := verb
		if action == "add" {
			action = "create"
		}
		if action == "rm" {
			action = "delete"
		}
		if err := requireArgs(rest, 1, "gopod credentials "+verb+" <kind> [id] [flags]"); err != nil {
			return err
		}
		kind := rest[0]
		a := map[string]any{"action": action, "kind": kind, "name": name, "provider": provider, "username": username, "url": rawURL, "token": token, "secretValue": secretValue, "driver": driver, "publicKey": pubKey, "privateKey": privKey}
		if action == "create" {
			return e.action("credentials_manage", a)
		}
		if err := requireArgs(rest, 2, "gopod credentials "+verb+" <kind> <id> [flags]"); err != nil {
			return err
		}
		a["id"] = rest[1]
		return e.action("credentials_manage", a)
	default:
		return fmt.Errorf("unknown credentials subcommand %q", verb)
	}
}

const usageNotifications = `Usage: gopod notifications <list|create|delete|test> [args] [flags]

  list                 List configured notification channels
  create --name n --provider discord|telegram|smtp|webhook [flags]
                       Create a notification channel
  delete <channelId>   Delete a notification channel
  test <channelId>     Send a test notification

Flags for create:
  --name, --provider, --webhook-url, --signing-secret,
  --bot-token, --chat-id,
  --smtp-host, --smtp-port, --smtp-user, --smtp-pass,
  --smtp-from, --smtp-to, --smtp-tls (starttls|tls|none),
  --events (comma-separated), --project, --service
`

func runNotifications(e *env, args []string) error {
	var name, provider, webhookURL, signingSecret, botToken, chatID string
	var smtpHost, smtpUser, smtpPass, smtpFrom, smtpTo, smtpTLS string
	var smtpPort int
	var eventsCSV, projectID, serviceID string
	pos, err := subFlags("notifications", args, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "channel display name")
		fs.StringVar(&provider, "provider", "", "provider: discord, telegram, smtp, webhook")
		fs.StringVar(&webhookURL, "webhook-url", "", "webhook URL (discord/webhook)")
		fs.StringVar(&signingSecret, "signing-secret", "", "optional HMAC signing secret (webhook)")
		fs.StringVar(&botToken, "bot-token", "", "bot token (telegram)")
		fs.StringVar(&chatID, "chat-id", "", "chat ID (telegram)")
		fs.StringVar(&smtpHost, "smtp-host", "", "SMTP server host")
		fs.IntVar(&smtpPort, "smtp-port", 587, "SMTP server port")
		fs.StringVar(&smtpUser, "smtp-user", "", "SMTP username")
		fs.StringVar(&smtpPass, "smtp-pass", "", "SMTP password")
		fs.StringVar(&smtpFrom, "smtp-from", "", "SMTP sender email")
		fs.StringVar(&smtpTo, "smtp-to", "", "comma-separated SMTP recipients")
		fs.StringVar(&smtpTLS, "smtp-tls", "starttls", "SMTP TLS mode: starttls, tls, none")
		fs.StringVar(&eventsCSV, "events", "", "comma-separated event keys")
		fs.StringVar(&projectID, "project", "", "optional project scope ID")
		fs.StringVar(&serviceID, "service", "", "optional service scope ID")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "ls", "":
		return e.action("notifications_manage", map[string]any{"action": "list"})
	case "create", "add":
		if name == "" || provider == "" {
			return errors.New("--name and --provider are required")
		}
		payload := map[string]any{
			"action":        "create",
			"name":          name,
			"provider":      provider,
			"webhookUrl":    webhookURL,
			"signingSecret": signingSecret,
			"botToken":      botToken,
			"chatId":        chatID,
			"smtpHost":      smtpHost,
			"smtpPort":      smtpPort,
			"smtpUser":      smtpUser,
			"smtpPass":      smtpPass,
			"smtpFrom":      smtpFrom,
			"smtpTo":        smtpTo,
			"smtpTls":       smtpTLS,
		}
		if projectID != "" {
			payload["projectId"] = projectID
		}
		if serviceID != "" {
			payload["serviceId"] = serviceID
		}
		if strings.TrimSpace(eventsCSV) != "" {
			parts := strings.Split(eventsCSV, ",")
			events := make([]string, 0, len(parts))
			for _, p := range parts {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					events = append(events, trimmed)
				}
			}
			payload["events"] = events
		}
		return e.action("notifications_manage", payload)
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod notifications delete <channelId>"); err != nil {
			return err
		}
		return e.action("notifications_manage", map[string]any{"action": "delete", "channelId": rest[0]})
	case "test":
		if err := requireArgs(rest, 1, "gopod notifications test <channelId>"); err != nil {
			return err
		}
		return e.action("notifications_manage", map[string]any{"action": "test", "channelId": rest[0]})
	default:
		return fmt.Errorf("unknown notifications subcommand %q", verb)
	}
}

const usageMFA = `Usage: gopod mfa <status|reset> [userId]

  status [userId]   Show whether TOTP MFA is enabled (defaults to current user)
  reset <userId>    Administrator recovery: disable TOTP MFA for a user
`

func runMFA(e *env, args []string) error {
	verb, rest := sub(args)
	switch verb {
	case "status", "":
		payload := map[string]any{"action": "status"}
		if len(rest) > 0 {
			payload["userId"] = rest[0]
		}
		return e.action("auth_mfa_manage", payload)
	case "reset", "disable":
		if err := requireArgs(rest, 1, "gopod mfa reset <userId>"); err != nil {
			return err
		}
		return e.action("auth_mfa_manage", map[string]any{"action": "admin_disable", "userId": rest[0]})
	default:
		return fmt.Errorf("unknown mfa subcommand %q", verb)
	}
}

const usageInvite = `Usage: gopod invite <list|create|revoke> [args] [flags]

  list                                           List pending, accepted, and expired invitations
  create <email> [--role member|admin] [--hours N]  Create a single-use invitation link (default 72h)
  revoke <invitationId>                          Revoke a pending invitation
`

func runInvite(e *env, args []string) error {
	var role string
	var hours int
	pos, err := subFlags("invite", args, func(fs *flag.FlagSet) {
		fs.StringVar(&role, "role", "member", "role assigned on acceptance: member or admin")
		fs.IntVar(&hours, "hours", 72, "link validity in hours (1-168)")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "":
		return e.action("auth_invitations_manage", map[string]any{"action": "list"})
	case "create":
		if err := requireArgs(rest, 1, "gopod invite create <email> [--role member|admin] [--hours N]"); err != nil {
			return err
		}
		return e.action("auth_invitations_manage", map[string]any{
			"action":         "create",
			"email":          rest[0],
			"role":           role,
			"expiresInHours": hours,
		})
	case "revoke", "delete":
		if err := requireArgs(rest, 1, "gopod invite revoke <invitationId>"); err != nil {
			return err
		}
		return e.action("auth_invitations_manage", map[string]any{"action": "revoke", "id": rest[0]})
	default:
		return fmt.Errorf("unknown invite subcommand %q", verb)
	}
}

const usageRepo = `Usage: gopod repo <apps|repos|branches|compose|tree|file> [args] [flags]

  apps                                   List configured GitHub Apps
  repos [--app appId]                    List accessible repositories (incl. private)
  branches <owner> <repo> [--app id]     List branches
  compose <owner> <repo> [--ref ref]     Find Compose manifests in the repository
  tree <owner> <repo> [--ref ref]        List repository tree
  file <owner> <repo> <path> [--ref ref] Read one repository file

Flags: --app appId --owner owner --repo repo --ref branch|tag|sha --path file
`

func runRepo(e *env, args []string) error {
	var app, owner, repo, ref, path string
	pos, err := subFlags("repo", args, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "GitHub App ID")
		fs.StringVar(&owner, "owner", "", "repository owner")
		fs.StringVar(&repo, "repo", "", "repository name")
		fs.StringVar(&ref, "ref", "", "branch, tag, or commit SHA")
		fs.StringVar(&path, "path", "", "file path")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	a := map[string]any{"appId": app, "owner": owner, "repo": repo, "ref": ref, "path": path}
	need := func() error { return requireArgs(rest, 2, "gopod repo "+verb+" <owner> <repo> [path]") }
	switch verb {
	case "apps":
		a["mode"] = "apps"
	case "repos":
		a["mode"] = "repos"
	case "branches":
		if err := need(); err != nil {
			return err
		}
		a["mode"] = "branches"
		if owner == "" {
			a["owner"] = rest[0]
		}
		if repo == "" {
			a["repo"] = rest[1]
		}
	case "compose":
		if err := need(); err != nil {
			return err
		}
		a["mode"] = "compose"
		if owner == "" {
			a["owner"] = rest[0]
		}
		if repo == "" {
			a["repo"] = rest[1]
		}
	case "tree":
		if err := need(); err != nil {
			return err
		}
		a["mode"] = "tree"
		if owner == "" {
			a["owner"] = rest[0]
		}
		if repo == "" {
			a["repo"] = rest[1]
		}
	case "file":
		if err := requireArgs(rest, 3, "gopod repo file <owner> <repo> <path>"); err != nil {
			return err
		}
		a["mode"] = "file"
		if owner == "" {
			a["owner"] = rest[0]
		}
		if repo == "" {
			a["repo"] = rest[1]
		}
		if path == "" {
			a["path"] = rest[2]
		}
	default:
		return fmt.Errorf("unknown repo subcommand %q", verb)
	}
	return e.action("repo_read", a)
}

const usagePod = `Usage: gopod pod <attach|detach> <serviceId> [flags]

  attach <serviceId> --pod <podName> [--ports 8080:80,8443:443]
  detach <serviceId> [--pod <podName>]

Attach or detach a service from a Podman pod.
`

func runPod(e *env, args []string) error {
	var podName, ports string
	pos, err := subFlags("pod", args, func(fs *flag.FlagSet) {
		fs.StringVar(&podName, "pod", "", "target pod name")
		fs.StringVar(&ports, "ports", "", "comma-separated port mappings")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	if verb != "attach" && verb != "detach" {
		return fmt.Errorf("unknown pod subcommand %q (use attach or detach)", verb)
	}
	if err := requireArgs(rest, 1, "gopod pod "+verb+" <serviceId>"); err != nil {
		return err
	}
	a := map[string]any{"action": verb, "serviceId": rest[0], "podName": podName}
	if ports != "" {
		a["ports"] = splitCSV(ports)
	}
	return e.action("pod_membership", a)
}

const usageTemplates = `Usage: gopod templates <subcommand> [args] [flags]

  list [--category c] [--source builtin|custom] [--q query]
  get <templateId>
  deploy <templateId> --project <projectId> [--name n] [--env KEY=VALUE ...] [--no-deploy]
  delete <templateId>
  delete-origin <origin>
  clear-builtins
  restore-builtins
  save --file template.json              Create a custom template from JSON
  update <templateId> --file template.json
  import-url <url> [--origin label]      Import templates from a JSON URL
  preview [templateId] [--compose-file path] [--env KEY=VALUE ...]
  preview --compose-file path --env KEY=VALUE
`

func runTemplates(e *env, args []string) error {
	var category, source, query, file, composeFile, origin, project, name string
	var noDeploy bool
	var envs stringList
	pos, err := subFlags("templates", args, func(fs *flag.FlagSet) {
		fs.StringVar(&category, "category", "", "category filter")
		fs.StringVar(&source, "source", "", "source filter: builtin or custom")
		fs.StringVar(&query, "q", "", "search query")
		fs.StringVar(&file, "file", "", "template JSON file or - for stdin")
		fs.StringVar(&composeFile, "compose-file", "", "Compose file for preview, or - for stdin")
		fs.StringVar(&origin, "origin", "", "origin label for URL import")
		fs.StringVar(&project, "project", "", "target project ID (for deploy)")
		fs.StringVar(&name, "name", "", "service name override (for deploy)")
		fs.BoolVar(&noDeploy, "no-deploy", false, "create service without triggering initial deployment")
		fs.Var(&envs, "env", "template env KEY=VALUE (repeatable)")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	decodeFile := func() (map[string]any, error) {
		if file == "" {
			return nil, errors.New("--file is required")
		}
		data, err := readInput(file)
		if err != nil {
			return nil, err
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			return nil, fmt.Errorf("parse template JSON: %w", err)
		}
		return payload, nil
	}
	switch verb {
	case "list", "ls", "":
		q := url.Values{}
		if category != "" {
			q.Set("category", category)
		}
		if source != "" {
			q.Set("source", source)
		}
		if query != "" {
			q.Set("q", query)
		}
		var out any
		if err := e.client.Do(http.MethodGet, "/api/templates?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "get":
		if err := requireArgs(rest, 1, "gopod templates get <templateId>"); err != nil {
			return err
		}
		var out any
		if err := e.client.Do(http.MethodGet, "/api/templates/"+url.PathEscape(rest[0]), nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod templates delete <templateId>"); err != nil {
			return err
		}
		return e.client.Do(http.MethodDelete, "/api/templates/"+url.PathEscape(rest[0]), nil, nil)
	case "save", "create":
		payload, err := decodeFile()
		if err != nil {
			return err
		}
		var out any
		if err := e.client.Do(http.MethodPost, "/api/templates", payload, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "update":
		if err := requireArgs(rest, 1, "gopod templates update <templateId> --file template.json"); err != nil {
			return err
		}
		payload, err := decodeFile()
		if err != nil {
			return err
		}
		var out any
		if err := e.client.Do(http.MethodPut, "/api/templates/"+url.PathEscape(rest[0]), payload, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "import-url", "import":
		target := ""
		if len(rest) > 0 {
			target = rest[0]
		}
		if target == "" {
			return errors.New("provide a URL: gopod templates import-url <url>")
		}
		payload := map[string]any{"url": target, "origin": origin}
		var out any
		if err := e.client.Do(http.MethodPost, "/api/templates/import-url", payload, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "preview":
		payload := map[string]any{}
		if len(rest) > 0 {
			payload["templateId"] = rest[0]
		}
		previewFile := composeFile
		if previewFile == "" {
			previewFile = file
		}
		if previewFile != "" {
			data, err := readInput(previewFile)
			if err != nil {
				return err
			}
			payload["compose"] = data
		}
		if len(envs) > 0 {
			env, err := parseAssignments(envs)
			if err != nil {
				return err
			}
			payload["env"] = env
		}
		var out any
		if err := e.client.Do(http.MethodPost, "/api/templates/preview", payload, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "deploy":
		if err := requireArgs(rest, 1, "gopod templates deploy <templateId> --project <projectId>"); err != nil {
			return err
		}
		if project == "" {
			return errors.New("--project is required")
		}
		payload := map[string]any{
			"action":     "deploy",
			"templateId": rest[0],
			"projectId":  project,
			"deployNow":  !noDeploy,
		}
		if name != "" {
			payload["name"] = name
		}
		if len(envs) > 0 {
			env, err := parseAssignments(envs)
			if err != nil {
				return err
			}
			payload["env"] = env
		}
		return e.action("templates_manage", payload)
	case "clear-builtins":
		var out any
		if err := e.client.Do(http.MethodDelete, "/api/templates?source=builtin", nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "delete-origin":
		if err := requireArgs(rest, 1, "gopod templates delete-origin <origin>"); err != nil {
			return err
		}
		var out any
		if err := e.client.Do(http.MethodDelete, "/api/templates?origin="+url.QueryEscape(rest[0]), nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "restore-builtins":
		var out any
		if err := e.client.Do(http.MethodPost, "/api/templates/restore-builtins", nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	default:
		return fmt.Errorf("unknown templates subcommand %q", verb)
	}
}

const usageTraffic = `Usage: gopod traffic [flags]

Query Caddy reverse proxy metrics and recent access logs.

Flags:
  --host <hostname>        Filter by hostname
  --status <2xx|3xx|4xx|5xx>
  --range <1h|24h|7d>
  --search <text>          Filter by path, host, or IP
  --limit <n>              Max log rows (default 25, max 100)
  --include-dashboard      Include GOPOD dashboard polling requests
`

func runTraffic(e *env, args []string) error {
	var host, status, timeRange, search string
	var limit int
	var includeDashboard bool
	_, err := subFlags("traffic", args, func(fs *flag.FlagSet) {
		fs.StringVar(&host, "host", "", "hostname filter")
		fs.StringVar(&status, "status", "", "status group: 2xx, 3xx, 4xx, or 5xx")
		fs.StringVar(&timeRange, "range", "", "time range: 1h, 24h, or 7d")
		fs.StringVar(&search, "search", "", "substring search")
		fs.IntVar(&limit, "limit", 25, "max access logs")
		fs.BoolVar(&includeDashboard, "include-dashboard", false, "include dashboard polling")
	})
	if err != nil {
		return err
	}
	payload := map[string]any{
		"excludeDashboard": !includeDashboard,
	}
	if host != "" {
		payload["host"] = host
	}
	if status != "" {
		payload["statusGroup"] = status
	}
	if timeRange != "" {
		payload["timeRange"] = timeRange
	}
	if search != "" {
		payload["search"] = search
	}
	if limit > 0 {
		payload["limit"] = limit
	}
	return e.action("traffic_summary", payload)
}

const usageOverview = `Usage: gopod overview

Show a compact cluster overview with host vitals, counts, active incidents, and latest deployments.
`

func runOverview(e *env, _ []string) error {
	return e.action("cluster_overview", map[string]any{})
}

const usageBatch = `Usage: gopod batch <inspect|lifecycle> [args] [flags]

  inspect (--services id1,id2 | --project <id>) [--include status,deployments,domains,logs,env] [--tail 30]
  lifecycle <start|stop|restart|deploy> (--services id1,id2 | --project <id>) [--dry-run]
`

func runBatch(e *env, args []string) error {
	var servicesCSV, project, includeCSV string
	var tail int
	var dryRun bool
	pos, err := subFlags("batch", args, func(fs *flag.FlagSet) {
		fs.StringVar(&servicesCSV, "services", "", "comma-separated service IDs")
		fs.StringVar(&project, "project", "", "target project ID")
		fs.StringVar(&includeCSV, "include", "", "comma-separated sections for inspect")
		fs.IntVar(&tail, "tail", 30, "log tail lines when include contains logs")
		fs.BoolVar(&dryRun, "dry-run", false, "preview targets without executing changes")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "inspect":
		payload := map[string]any{}
		if servicesCSV != "" {
			payload["serviceIds"] = splitCSV(servicesCSV)
		}
		if project != "" {
			payload["projectId"] = project
		}
		if includeCSV != "" {
			payload["include"] = splitCSV(includeCSV)
		}
		if tail > 0 {
			payload["tail"] = tail
		}
		return e.action("batch_service_inspect", payload)
	case "lifecycle":
		if err := requireArgs(rest, 1, "gopod batch lifecycle <start|stop|restart|deploy> (--services id1,id2 | --project <id>)"); err != nil {
			return err
		}
		payload := map[string]any{
			"action": rest[0],
			"dryRun": dryRun,
		}
		if servicesCSV != "" {
			payload["serviceIds"] = splitCSV(servicesCSV)
		}
		if project != "" {
			payload["projectId"] = project
		}
		return e.action("batch_service_lifecycle", payload)
	default:
		return fmt.Errorf("unknown batch subcommand %q (use inspect or lifecycle)", verb)
	}
}
