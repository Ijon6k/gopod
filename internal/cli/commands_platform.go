package cli

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const usageDomains = `Usage: gopod domains <subcommand> [args] [flags]

  list [--project id]
  add <hostname> --project id --service id [--port N] [--path /] [--no-tls] [--websocket]
  update <domainId> --project id --service id --hostname h [--port N] [--path /] [--container c] [--no-tls] [--websocket]
  delete <domainId>
  revalidate [domainId] [--reload]    Re-check DNS and optionally reload Caddy
  maintenance <domainId> --enable|--disable [--html-file page.html]
  uptime [domainId] [--project id]    Show uptime status or incident history

Omitted flags on update keep the domain's existing settings.

Examples:
  gopod domains add app.example.com --project shop --service shop-web-1a2b3c --port 80
`

const usageGitProviders = `Usage: gopod git-providers <list|test|repos|branches> [id] [flags]

  list                                    List configured Git providers (metadata only)
  test <credentialId>                     Verify provider token connectivity
  repos <credentialId> [--query text]     List accessible repositories
  branches <credentialId> --repo owner/name
                                          List branches for a repository
`

func runGitProviders(e *env, args []string) error {
	var query, repo string
	pos, err := subFlags("git-providers", args, func(fs *flag.FlagSet) {
		fs.StringVar(&query, "query", "", "repository search filter")
		fs.StringVar(&repo, "repo", "", "repository full name (owner/repo)")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "ls", "":
		return e.action("git_providers_browse", map[string]any{"action": "list"})
	case "test":
		if err := requireArgs(rest, 1, "gopod git-providers test <credentialId>"); err != nil {
			return err
		}
		return e.action("git_providers_browse", map[string]any{"action": "test", "credentialId": rest[0]})
	case "repos":
		if err := requireArgs(rest, 1, "gopod git-providers repos <credentialId> [--query text]"); err != nil {
			return err
		}
		return e.action("git_providers_browse", map[string]any{"action": "repos", "credentialId": rest[0], "query": query})
	case "branches":
		if err := requireArgs(rest, 1, "gopod git-providers branches <credentialId> --repo owner/name"); err != nil {
			return err
		}
		if repo == "" {
			return errors.New("--repo is required for branches")
		}
		return e.action("git_providers_browse", map[string]any{"action": "branches", "credentialId": rest[0], "repo": repo})
	default:
		return fmt.Errorf("unknown git-providers subcommand %q", verb)
	}
}

const usageDNS = `Usage: gopod dns <list|create|delete|test|zones> [args] [flags]

  list                                    List configured DNS providers
  create --name n --type cloudflare|hetzner|digitalocean|porkbun|route53|webhook
         [--token tok] [--api-key k --secret-key s] [--region r] [--url webhookUrl]
  delete <providerId>                     Delete a DNS provider
  test <providerId>                       Test provider credentials
  zones <providerId>                      List DNS zones managed by provider
`

func runDNS(e *env, args []string) error {
	var name, ptype, token, apiKey, secretKey, region, hookURL, authHeader, signingSecret string
	pos, err := subFlags("dns", args, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "provider display name")
		fs.StringVar(&ptype, "type", "", "provider type: cloudflare, hetzner, digitalocean, porkbun, route53, webhook")
		fs.StringVar(&token, "token", "", "API token or bearer secret")
		fs.StringVar(&apiKey, "api-key", "", "API key / AWS access key ID")
		fs.StringVar(&secretKey, "secret-key", "", "Secret API key / AWS secret access key")
		fs.StringVar(&region, "region", "", "AWS region (route53)")
		fs.StringVar(&hookURL, "url", "", "Custom webhook URL")
		fs.StringVar(&authHeader, "auth-header", "", "Custom webhook auth header name")
		fs.StringVar(&signingSecret, "signing-secret", "", "Webhook HMAC signing secret")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "ls", "":
		return e.action("dns_providers_manage", map[string]any{"action": "list"})
	case "create", "add":
		if name == "" || ptype == "" {
			return errors.New("--name and --type are required")
		}
		creds := map[string]string{}
		cfg := map[string]string{}
		switch strings.ToLower(ptype) {
		case "cloudflare", "hetzner", "digitalocean":
			if token != "" {
				creds["apiToken"] = token
			}
		case "porkbun":
			if apiKey != "" {
				creds["apiKey"] = apiKey
			}
			if secretKey != "" {
				creds["secretApiKey"] = secretKey
			}
		case "route53":
			if apiKey != "" {
				creds["accessKeyId"] = apiKey
			}
			if secretKey != "" {
				creds["secretAccessKey"] = secretKey
			}
			if region != "" {
				cfg["region"] = region
			}
		case "webhook":
			if hookURL != "" {
				cfg["url"] = hookURL
			}
			if authHeader != "" {
				cfg["authHeader"] = authHeader
			}
			if token != "" {
				creds["authToken"] = token
			}
			if signingSecret != "" {
				creds["signingSecret"] = signingSecret
			}
		}
		return e.action("dns_providers_manage", map[string]any{
			"action": "create", "name": name, "providerType": ptype, "credentials": creds, "config": cfg,
		})
	case "delete", "rm", "test", "zones":
		if err := requireArgs(rest, 1, "gopod dns "+verb+" <providerId>"); err != nil {
			return err
		}
		act := verb
		if act == "rm" {
			act = "delete"
		}
		return e.action("dns_providers_manage", map[string]any{"action": act, "id": rest[0]})
	default:
		return fmt.Errorf("unknown dns subcommand %q", verb)
	}
}

func runDomains(e *env, args []string) error {
	var project, service, hostname, path, container, htmlFile string
	var port int
	var noTLS, websocket, reload, deleteDNS, enableMaint, disableMaint bool
	var fs *flag.FlagSet
	pos, err := subFlags("domains", args, func(f *flag.FlagSet) {
		fs = f
		f.StringVar(&project, "project", "", "project id")
		f.StringVar(&service, "service", "", "service id")
		f.StringVar(&hostname, "hostname", "", "hostname")
		f.StringVar(&path, "path", "/", "path prefix")
		f.StringVar(&container, "container", "", "target container")
		f.StringVar(&htmlFile, "html-file", "", "path to custom maintenance HTML file")
		f.IntVar(&port, "port", 80, "container port")
		f.BoolVar(&noTLS, "no-tls", false, "disable automatic HTTPS")
		f.BoolVar(&websocket, "websocket", false, "enable websocket forwarding")
		f.BoolVar(&reload, "reload", false, "reload Caddy")
		f.BoolVar(&deleteDNS, "delete-dns", false, "also delete synced DNS record at provider")
		f.BoolVar(&enableMaint, "enable", false, "enable maintenance mode")
		f.BoolVar(&disableMaint, "disable", false, "disable maintenance mode")
	})
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	verb, rest := sub(pos)
	build := func(id, host string) map[string]any {
		return map[string]any{
			"id": id, "projectId": project, "serviceId": service, "hostname": host,
			"containerPort": port, "pathPrefix": path, "tls": !noTLS, "httpsRedirect": !noTLS,
			"websocket": websocket, "targetContainer": container,
		}
	}
	switch verb {
	case "list", "ls", "":
		return e.action("domains_list", map[string]any{"projectId": project})
	case "add":
		if err := requireArgs(rest, 1, "gopod domains add <hostname> --project id --service id"); err != nil {
			return err
		}
		if project == "" || service == "" {
			return errors.New("--project and --service are required")
		}
		return e.action("domains_upsert", build("", rest[0]))
	case "update":
		if err := requireArgs(rest, 1, "gopod domains update <domainId> ..."); err != nil {
			return err
		}
		if project == "" || service == "" || hostname == "" {
			return errors.New("--project, --service, and --hostname are required")
		}
		payload := build(rest[0], hostname)
		existing, err := findDomain(e, project, rest[0])
		if err != nil {
			return err
		}
		if existing != nil {
			if !set["port"] {
				payload["containerPort"] = existing["containerPort"]
			}
			if !set["path"] {
				payload["pathPrefix"] = existing["pathPrefix"]
			}
			if !set["no-tls"] {
				payload["tls"] = existing["tls"]
				payload["httpsRedirect"] = existing["httpsRedirect"]
			}
			if !set["websocket"] {
				payload["websocket"] = existing["websocket"]
			}
			if !set["container"] {
				payload["targetContainer"] = ""
				if v, ok := existing["targetContainer"]; ok {
					payload["targetContainer"] = v
				}
			}
			for _, k := range []string{"stripPathPrefix", "cors", "hsts", "basicAuth", "basicAuthUser"} {
				if v, ok := existing[k]; ok {
					payload[k] = v
				}
			}
		}
		return e.action("domains_upsert", payload)
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod domains delete <domainId> [--delete-dns]"); err != nil {
			return err
		}
		return e.action("domains_delete", map[string]any{"domainId": rest[0], "deleteDnsRecord": deleteDNS})
	case "revalidate":
		a := map[string]any{"caddyReload": reload}
		if len(rest) > 0 {
			a["domainId"] = rest[0]
		}
		return e.action("domains_revalidate_dns", a)
	case "maintenance":
		if err := requireArgs(rest, 1, "gopod domains maintenance <domainId> --enable|--disable [--html-file page.html]"); err != nil {
			return err
		}
		if enableMaint == disableMaint {
			return errors.New("specify exactly one of --enable or --disable")
		}
		a := map[string]any{"domainId": rest[0], "enabled": enableMaint}
		if htmlFile != "" {
			raw, err := os.ReadFile(htmlFile)
			if err != nil {
				return fmt.Errorf("read maintenance html file: %w", err)
			}
			a["html"] = string(raw)
		}
		return e.action("domains_maintenance", a)
	case "uptime":
		a := map[string]any{"projectId": project}
		if len(rest) > 0 {
			a["domainId"] = rest[0]
		}
		return e.action("uptime_status", a)
	default:
		return fmt.Errorf("unknown domains subcommand %q", verb)
	}
}

func findDomain(e *env, project, id string) (map[string]any, error) {
	res, err := e.client.Action("domains_list", map[string]any{"projectId": project})
	if err != nil {
		return nil, err
	}
	m, _ := res.(map[string]any)
	rows, _ := m["domains"].([]any)
	for _, r := range rows {
		d, _ := r.(map[string]any)
		if d["id"] == id {
			return d, nil
		}
	}
	return nil, nil
}

const usageBackups = `Usage: gopod backups <subcommand> [args] [flags]

Volume backups and snapshots:
  list [--project id]
  create --project id --volume name [--service id] [--destination id]
  delete <snapshotId>
  restore <snapshotId>
  verify <snapshotId>                         Verify remote S3 object checksum/size

Remote S3-compatible destinations:
  destinations list
  destinations create --name n --endpoint url --bucket b --access-key k --secret-key s
                      [--region us-east-1] [--prefix p] [--path-style]
  destinations test <destinationId>
  destinations delete <destinationId>

Automated schedules:
  schedules list [--project id]
  schedules create --project id --volume target --cron "0 2 * * *" [--service id]
                   [--label text] [--retention 7] [--destination id] [--disabled]
  schedules toggle <scheduleId>
  schedules delete <scheduleId>

Database logical dumps/restores:
  db dump --project id --service id --engine postgres|mysql|mariadb|mongodb|redis
          [--database db] [--username u] [--password p] [--container name] [--destination id]
  db restore <snapshotId> [--service id] [--container name] [--database db] [--username u] [--password p]

Examples:
  gopod backups destinations create --name S3 --endpoint https://s3.example.com --bucket backups --access-key AK --secret-key SK --path-style
  gopod backups schedules create --project shop --volume shop_data --cron "0 2 * * *" --destination dest-1
  gopod backups db dump --project shop --service shop-db-1 --engine postgres --database app --username app --password secret
`

func runBackups(e *env, args []string) error {
	var project, volume, service, destination, name, endpoint, region, bucket, prefix string
	var accessKey, secretKey, cron, label, engine, database, username, password, container, secret string
	var retention int
	var pathStyle, disabled bool
	pos, err := subFlags("backups", args, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "project id")
		fs.StringVar(&volume, "volume", "", "volume name or db:<engine> or system:gopod")
		fs.StringVar(&service, "service", "", "service id")
		fs.StringVar(&destination, "destination", "", "remote destination id")
		fs.StringVar(&name, "name", "", "destination/schedule display name")
		fs.StringVar(&endpoint, "endpoint", "", "S3 endpoint URL")
		fs.StringVar(&region, "region", "", "S3 region (default us-east-1)")
		fs.StringVar(&bucket, "bucket", "", "S3 bucket")
		fs.StringVar(&prefix, "prefix", "", "S3 object key prefix")
		fs.StringVar(&accessKey, "access-key", "", "S3 access key ID")
		fs.StringVar(&secretKey, "secret-key", "", "S3 secret access key")
		fs.StringVar(&cron, "cron", "", "5-field cron expression")
		fs.StringVar(&label, "label", "", "schedule label")
		fs.StringVar(&engine, "engine", "", "database engine: postgres, mysql, mariadb, mongodb, redis")
		fs.StringVar(&database, "database", "", "database name")
		fs.StringVar(&username, "username", "", "database username")
		fs.StringVar(&password, "password", "", "database password")
		fs.StringVar(&container, "container", "", "container name override")
		fs.StringVar(&secret, "secret", "", "recovery key or backup passphrase for test-decrypt")
		fs.IntVar(&retention, "retention", 0, "schedule retention count (default 7)")
		fs.BoolVar(&pathStyle, "path-style", false, "use path-style S3 URLs")
		fs.BoolVar(&disabled, "disabled", false, "create schedule disabled")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "ls", "":
		return e.action("backups_manage", map[string]any{"action": "list", "projectId": project})
	case "create":
		if project == "" || volume == "" {
			return errors.New("--project and --volume are required")
		}
		return e.action("backups_manage", map[string]any{"action": "create", "projectId": project, "volumeName": volume, "serviceId": service, "destinationId": destination})
	case "delete", "rm", "restore", "verify":
		if err := requireArgs(rest, 1, "gopod backups "+verb+" <snapshotId>"); err != nil {
			return err
		}
		if verb == "verify" {
			return e.action("backup_verify", map[string]any{"snapshotId": rest[0]})
		}
		act := verb
		if act == "rm" {
			act = "delete"
		}
		return e.action("backups_manage", map[string]any{"action": act, "snapshotId": rest[0]})
	case "destinations", "dest", "destination":
		subverb, srest := sub(rest)
		switch subverb {
		case "list", "ls", "":
			return e.action("backup_destinations", map[string]any{"action": "list"})
		case "create", "add":
			a := map[string]any{"action": "create", "name": name, "endpoint": endpoint, "region": region, "bucket": bucket, "prefix": prefix, "accessKey": accessKey, "secretKey": secretKey, "forcePathStyle": pathStyle}
			return e.action("backup_destinations", a)
		case "test":
			if err := requireArgs(srest, 1, "gopod backups destinations test <destinationId>"); err != nil {
				return err
			}
			return e.action("backup_destinations", map[string]any{"action": "test", "destinationId": srest[0]})
		case "delete", "rm":
			if err := requireArgs(srest, 1, "gopod backups destinations delete <destinationId>"); err != nil {
				return err
			}
			return e.action("backup_destinations", map[string]any{"action": "delete", "destinationId": srest[0]})
		default:
			return fmt.Errorf("unknown backups destinations subcommand %q", subverb)
		}
	case "recovery-key":
		subverb, srest := sub(rest)
		switch subverb {
		case "status", "":
			return e.action("system_backup_recovery_key", map[string]any{"action": "status"})
		case "generate":
			return e.action("system_backup_recovery_key", map[string]any{"action": "generate"})
		case "disable":
			return e.action("system_backup_recovery_key", map[string]any{"action": "disable"})
		case "test-decrypt":
			if err := requireArgs(srest, 1, "gopod backups recovery-key test-decrypt <snapshotId> --secret <key>"); err != nil {
				return err
			}
			if secret == "" {
				return errors.New("--secret is required for test-decrypt")
			}
			return e.action("system_backup_recovery_key", map[string]any{"action": "test_decrypt", "snapshotId": srest[0], "secret": secret})
		default:
			return fmt.Errorf("unknown backups recovery-key subcommand %q", subverb)
		}
	case "schedules", "schedule":
		subverb, srest := sub(rest)
		switch subverb {
		case "list", "ls", "":
			return e.action("backup_schedules", map[string]any{"action": "list", "projectId": project})
		case "create", "add":
			a := map[string]any{"action": "create", "projectId": project, "serviceId": service, "volumeName": volume, "cron": cron, "label": label, "destinationId": destination, "enabled": !disabled}
			if retention > 0 {
				a["retentionCount"] = retention
			}
			return e.action("backup_schedules", a)
		case "toggle":
			if err := requireArgs(srest, 1, "gopod backups schedules toggle <scheduleId>"); err != nil {
				return err
			}
			return e.action("backup_schedules", map[string]any{"action": "toggle", "scheduleId": srest[0]})
		case "delete", "rm":
			if err := requireArgs(srest, 1, "gopod backups schedules delete <scheduleId>"); err != nil {
				return err
			}
			return e.action("backup_schedules", map[string]any{"action": "delete", "scheduleId": srest[0]})
		default:
			return fmt.Errorf("unknown backups schedules subcommand %q", subverb)
		}
	case "db", "database":
		subverb, drest := sub(rest)
		switch subverb {
		case "dump":
			a := map[string]any{"action": "dump", "projectId": project, "serviceId": service, "engine": engine, "database": database, "username": username, "password": password, "containerName": container, "destinationId": destination}
			return e.action("db_backup_restore", a)
		case "restore":
			if err := requireArgs(drest, 1, "gopod backups db restore <snapshotId>"); err != nil {
				return err
			}
			a := map[string]any{"action": "restore", "snapshotId": drest[0], "serviceId": service, "containerName": container, "database": database, "username": username, "password": password}
			return e.action("db_backup_restore", a)
		default:
			return fmt.Errorf("unknown backups db subcommand %q", subverb)
		}
	default:
		return fmt.Errorf("unknown backups subcommand %q", verb)
	}
}

const usageGC = `Usage: gopod gc <preview|run> [--volumes]

  preview          Show reclaimable images, containers, unit files, and volumes
  run [--volumes]  Reclaim them (orphaned volumes only with --volumes)
`

func runGC(e *env, args []string) error {
	var volumes bool
	pos, err := subFlags("gc", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&volumes, "volumes", false, "include orphaned volumes")
	})
	if err != nil {
		return err
	}
	verb, _ := sub(pos)
	switch verb {
	case "preview", "":
		return e.action("storage_gc", map[string]any{"mode": "preview"})
	case "run":
		return e.action("storage_gc", map[string]any{"mode": "run", "includeVolumes": volumes})
	default:
		return fmt.Errorf("unknown gc subcommand %q", verb)
	}
}

const usageRuntime = `Usage: gopod runtime <inventory command|action command>

Inventory (read-only):
  containers | images | volumes | networks | pods | quadlets

Mutations:
  action <start|stop|restart|remove|create|connect|disconnect> <kind> <id> [--force]
  start|stop|restart <container|pod> <id>
  remove <container|pod|image|volume|network> <id> [--force]
  network create <name> [--internal] [--subnet cidr]
  network connect <name> --container <id>
  network disconnect <name> --container <id>
  network remove <name>

Examples:
  gopod runtime containers
  gopod runtime restart container web-1
  gopod runtime network create app-net --internal
  gopod runtime network connect app-net --container api-1
  gopod runtime remove volume old_data --force
`

func runRuntime(e *env, args []string) error {
	var force, internal bool
	var container, subnet string
	pos, err := subFlags("runtime", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&force, "force", false, "force removal when applicable")
		fs.BoolVar(&internal, "internal", false, "create an internal isolated network")
		fs.StringVar(&subnet, "subnet", "", "CIDR subnet for network create")
		fs.StringVar(&container, "container", "", "container name or ID for network connect/disconnect")
	})
	if err != nil {
		return err
	}
	kind, rest := sub(pos)
	switch kind {
	case "containers", "images", "volumes", "networks", "pods", "quadlets":
		if len(rest) > 0 {
			// Allow shorthand: runtime <action> <kind> <id> is handled below,
			// so inventory commands do not accept trailing arguments.
			return fmt.Errorf("unexpected argument %q for runtime inventory", rest[0])
		}
		return e.action("runtime_inventory", map[string]any{"kind": kind})
	case "network":
		if len(rest) < 2 {
			return errors.New("usage: gopod runtime network <create|connect|disconnect|remove> <name> [flags]")
		}
		subAct := strings.ToLower(strings.TrimSpace(rest[0]))
		netName := rest[1]
		a := map[string]any{"kind": "network", "id": netName, "action": subAct}
		switch subAct {
		case "create":
			if internal {
				a["internal"] = true
			}
			if subnet != "" {
				a["subnet"] = subnet
			}
		case "connect", "disconnect":
			if strings.TrimSpace(container) == "" {
				return fmt.Errorf("--container is required for network %s", subAct)
			}
			a["container"] = container
		case "remove", "rm":
			a["action"] = "remove"
		default:
			return fmt.Errorf("unknown network action %q", subAct)
		}
		return e.action("runtime_action", a)
	case "action", "start", "stop", "restart", "remove", "rm":
		action := kind
		if kind == "action" {
			if len(rest) < 3 {
				return fmt.Errorf("usage: gopod runtime action <start|stop|restart|remove> <kind> <id> [--force]")
			}
			action = rest[0]
			rest = rest[1:]
		}
		if len(rest) < 2 {
			return fmt.Errorf("usage: gopod runtime %s <kind> <id> [--force]", action)
		}
		if action == "rm" {
			action = "remove"
		}
		kind := strings.TrimSuffix(rest[0], "s")
		switch kind {
		case "container", "pod", "image", "volume", "network":
		default:
			return fmt.Errorf("unknown runtime resource kind %q", rest[0])
		}
		return e.action("runtime_action", map[string]any{"kind": kind, "id": rest[1], "action": action, "force": force})
	case "":
		return errors.New("specify containers, images, volumes, networks, pods, quadlets, or action")
	default:
		return fmt.Errorf("unknown runtime resource or action %q", kind)
	}
}

const usageAudit = `Usage: gopod audit <list|trail|show> [flags]

  list [--source audit|activity] [--category c] [--action a] [--actor who]
       [--status s] [--project id] [--service id] [--from time] [--to time]
       [--limit N] [--offset N]
  trail [same filters] [--cursor token] [--limit N]
       Cursor-based audit trail from GET /api/audit-log (newest first)
  show <eventId>                      Show one canonical audit event

--activity is shorthand for --source activity on list.
`

func runAudit(e *env, args []string) error {
	var activity bool
	var source, category, action, actor, status, project, service, from, to, cursor, trailLimit string
	var limit, offset int
	pos, err := subFlags("audit", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&activity, "activity", false, "activity log instead of audit log")
		fs.StringVar(&source, "source", "", "audit or activity")
		fs.StringVar(&category, "category", "", "audit category")
		fs.StringVar(&action, "action", "", "exact action filter")
		fs.StringVar(&actor, "actor", "", "actor substring filter")
		fs.StringVar(&status, "status", "", "outcome/status filter")
		fs.StringVar(&project, "project", "", "project id")
		fs.StringVar(&service, "service", "", "service id")
		fs.StringVar(&from, "from", "", "start time (RFC3339 or YYYY-MM-DD)")
		fs.StringVar(&to, "to", "", "end time (RFC3339 or YYYY-MM-DD)")
		fs.StringVar(&cursor, "cursor", "", "cursor for trail")
		fs.StringVar(&trailLimit, "trail-limit", "", "trail page size (default 50)")
		fs.IntVar(&limit, "limit", 50, "max entries")
		fs.IntVar(&offset, "offset", 0, "offset for list")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	a := map[string]any{"source": source, "category": category, "action": action, "actor": actor, "status": status, "projectId": project, "serviceId": service, "from": from, "to": to, "limit": limit, "offset": offset}
	if source == "" {
		if activity {
			a["source"] = "activity"
		} else {
			a["source"] = "audit"
		}
	}
	query := map[string]string{}
	if project != "" {
		query["projectId"] = project
	}
	if service != "" {
		query["serviceId"] = service
	}
	if category != "" {
		query["category"] = category
	}
	if action != "" {
		query["action"] = action
	}
	if actor != "" {
		query["actor"] = actor
	}
	if status != "" {
		query["status"] = status
	}
	if source != "" {
		query["source"] = source
	}
	if from != "" {
		query["from"] = from
	}
	if to != "" {
		query["to"] = to
	}
	switch verb {
	case "", "list", "ls", "query":
		return e.action("audit_query", a)
	case "trail":
		q := url.Values{}
		for k, v := range query {
			q.Set(k, v)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if trailLimit != "" {
			q.Set("limit", trailLimit)
		} else {
			q.Set("limit", strconv.Itoa(limit))
		}
		var out any
		if err := e.client.Do(http.MethodGet, "/api/audit-log?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	case "show", "get":
		if err := requireArgs(rest, 1, "gopod audit show <eventId>"); err != nil {
			return err
		}
		var out any
		if err := e.client.Do(http.MethodGet, "/api/audit-log/"+url.PathEscape(rest[0]), nil, &out); err != nil {
			return err
		}
		e.emit(out)
		return nil
	default:
		return fmt.Errorf("unknown audit subcommand %q", verb)
	}
}

const usageActions = `Usage: gopod actions [run <name> [key=value...]]

  (no args)                 List actions allowed for the current token
  run <name> key=value...   Call any action directly (values parsed as int/bool when possible)
`

func runActions(e *env, args []string) error {
	verb, rest := sub(args)
	if verb == "" || verb == "list" || verb == "ls" {
		var res map[string]any
		if err := e.client.Do(http.MethodGet, "/api/actions", nil, &res); err != nil {
			return err
		}
		if e.g.json {
			printJSON(e.out, res)
			return nil
		}
		rows, _ := res["actions"].([]any)
		for _, r := range rows {
			m, _ := r.(map[string]any)
			fmt.Fprintf(e.out, "%-26s %-12s %s\n", scalar(m["name"]), scalar(m["riskLevel"]), truncate(scalar(m["description"]), 80))
		}
		return nil
	}
	if verb != "run" {
		return fmt.Errorf("unknown actions subcommand %q", verb)
	}
	if err := requireArgs(rest, 1, "gopod actions run <name> key=value..."); err != nil {
		return err
	}
	a := map[string]any{}
	for _, kv := range rest[1:] {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return fmt.Errorf("invalid argument %q (expected key=value)", kv)
		}
		if n, err := strconv.Atoi(v); err == nil {
			a[k] = n
		} else if b, err := strconv.ParseBool(v); err == nil {
			a[k] = b
		} else {
			a[k] = v
		}
	}
	return e.action(rest[0], a)
}
