package cli

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const usageDomains = `Usage: gopod domains <subcommand> [args] [flags]

  list [--project id]
  add <hostname> --project id --service id [--port N] [--path /] [--no-tls] [--websocket]
  update <domainId> --project id --service id --hostname h [--port N]
  delete <domainId>
  revalidate [domainId] [--reload]    Re-check DNS and optionally reload Caddy

Examples:
  gopod domains add app.example.com --project shop --service shop-web-1a2b3c --port 80
`

func runDomains(e *env, args []string) error {
	var project, service, hostname, path, container string
	var port int
	var noTLS, websocket, reload bool
	pos, err := subFlags("domains", args, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "project id")
		fs.StringVar(&service, "service", "", "service id")
		fs.StringVar(&hostname, "hostname", "", "hostname")
		fs.StringVar(&path, "path", "/", "path prefix")
		fs.StringVar(&container, "container", "", "target container")
		fs.IntVar(&port, "port", 80, "container port")
		fs.BoolVar(&noTLS, "no-tls", false, "disable automatic HTTPS")
		fs.BoolVar(&websocket, "websocket", false, "enable websocket forwarding")
		fs.BoolVar(&reload, "reload", false, "reload Caddy")
	})
	if err != nil {
		return err
	}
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
		return e.action("domains_upsert", build(rest[0], hostname))
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod domains delete <domainId>"); err != nil {
			return err
		}
		return e.action("domains_delete", map[string]any{"domainId": rest[0]})
	case "revalidate":
		a := map[string]any{"caddyReload": reload}
		if len(rest) > 0 {
			a["domainId"] = rest[0]
		}
		return e.action("domains_revalidate_dns", a)
	default:
		return fmt.Errorf("unknown domains subcommand %q", verb)
	}
}

const usageBackups = `Usage: gopod backups <subcommand> [args]

  list [--project id]
  create --project id --volume name [--service id] [--destination id]
  delete <snapshotId>
  restore <snapshotId>
`

func runBackups(e *env, args []string) error {
	var project, volume, service, destination string
	pos, err := subFlags("backups", args, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "project id")
		fs.StringVar(&volume, "volume", "", "volume name")
		fs.StringVar(&service, "service", "", "service id")
		fs.StringVar(&destination, "destination", "", "remote destination id")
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
	case "delete", "rm", "restore":
		if err := requireArgs(rest, 1, "gopod backups "+verb+" <snapshotId>"); err != nil {
			return err
		}
		act := verb
		if act == "rm" {
			act = "delete"
		}
		return e.action("backups_manage", map[string]any{"action": act, "snapshotId": rest[0]})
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

const usageRuntime = `Usage: gopod runtime <containers|images|volumes|networks|pods|quadlets>

Lists Podman runtime inventory on the server.
`

func runRuntime(e *env, args []string) error {
	kind, _ := sub(args)
	switch kind {
	case "containers", "images", "volumes", "networks", "pods", "quadlets":
		return e.action("runtime_inventory", map[string]any{"kind": kind})
	case "":
		return errors.New("specify containers, images, volumes, networks, pods, or quadlets")
	default:
		return fmt.Errorf("unknown runtime kind %q", kind)
	}
}

const usageAudit = `Usage: gopod audit list [--activity] [--category c] [--project id] [--limit N]

Shows security audit logs (default) or operational activity (--activity).
`

func runAudit(e *env, args []string) error {
	var activity bool
	var category, project string
	var limit int
	pos, err := subFlags("audit", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&activity, "activity", false, "activity log instead of audit log")
		fs.StringVar(&category, "category", "", "audit category")
		fs.StringVar(&project, "project", "", "project id")
		fs.IntVar(&limit, "limit", 50, "max entries")
	})
	if err != nil {
		return err
	}
	verb, _ := sub(pos)
	if verb != "" && verb != "list" && verb != "ls" {
		return fmt.Errorf("unknown audit subcommand %q", verb)
	}
	source := "audit"
	if activity {
		source = "activity"
	}
	return e.action("audit_query", map[string]any{"source": source, "category": category, "projectId": project, "limit": limit})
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
