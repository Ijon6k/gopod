package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const usageProjects = `Usage: gopod projects <list|get|create|delete> [args]

  list                                    List accessible projects
  get <projectId>                         Show a project with services and domains
  create <name> [--id slug] [--description text]
  delete <projectId>                      Delete an empty project

Examples:
  gopod projects list
  gopod projects create "Web Shop" --id shop
`

func runProjects(e *env, args []string) error {
	var id, desc string
	pos, err := subFlags("projects", args, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "project slug")
		fs.StringVar(&desc, "description", "", "description")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	switch verb {
	case "list", "ls", "":
		return e.action("projects_list", nil)
	case "get":
		if err := requireArgs(rest, 1, "gopod projects get <projectId>"); err != nil {
			return err
		}
		return e.action("projects_get", map[string]any{"projectId": rest[0]})
	case "create":
		if err := requireArgs(rest, 1, "gopod projects create <name>"); err != nil {
			return err
		}
		return e.action("projects_create", map[string]any{"name": rest[0], "id": id, "description": desc})
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod projects delete <projectId>"); err != nil {
			return err
		}
		return e.action("projects_delete", map[string]any{"projectId": rest[0]})
	default:
		return fmt.Errorf("unknown projects subcommand %q", verb)
	}
}

const usageServices = `Usage: gopod services <subcommand> [args] [flags]

  list [--project id]                     List services
  get <serviceId>                         Show service configuration (secrets masked)
  create --project id --name n --type t [--image img] [--port N] [--git-repo url] [--branch b]
  update <serviceId> [--image img] [--branch b] [--port N] [--name n] [--description d]
  delete <serviceId> [--volumes]          Delete a service (optionally its volumes)
  deploy <serviceId>                      Start a new deployment
  start|stop|restart <serviceId>          Control the running workload
  cancel <serviceId> [--deployment id]    Cancel an in-flight deployment
  rollback <serviceId> --deployment id    Roll back to a previous deployment

Types: application, compose, database, quadlet, pod

Examples:
  gopod services list --project shop
  gopod services create --project shop --name web --type application --image nginx:alpine --port 80
  gopod services deploy shop-web-1a2b3c
  gopod services rollback shop-web-1a2b3c --deployment dep-123
`

func runServices(e *env, args []string) error {
	var project, name, typ, image, gitRepo, branch, description, deployment string
	var port int
	var volumes bool
	pos, err := subFlags("services", args, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "project id")
		fs.StringVar(&name, "name", "", "service name")
		fs.StringVar(&typ, "type", "", "service type")
		fs.StringVar(&image, "image", "", "container image")
		fs.StringVar(&gitRepo, "git-repo", "", "git repository url")
		fs.StringVar(&branch, "branch", "", "git branch")
		fs.StringVar(&description, "description", "", "description")
		fs.StringVar(&deployment, "deployment", "", "deployment id")
		fs.IntVar(&port, "port", 0, "container port")
		fs.BoolVar(&volumes, "volumes", false, "also delete volumes")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	need := func() error { return requireArgs(rest, 1, "gopod services "+verb+" <serviceId>") }
	switch verb {
	case "list", "ls", "":
		return e.action("services_list", map[string]any{"projectId": project})
	case "get":
		if err := need(); err != nil {
			return err
		}
		return e.action("services_get", map[string]any{"serviceId": rest[0]})
	case "create":
		if project == "" || name == "" || typ == "" {
			return errors.New("--project, --name, and --type are required")
		}
		a := map[string]any{"projectId": project, "name": name, "type": typ}
		if image != "" {
			a["image"] = image
			a["sourceType"] = "image"
		}
		if gitRepo != "" {
			a["gitRepo"] = gitRepo
			a["sourceType"] = "git"
		}
		if branch != "" {
			a["gitBranch"] = branch
		}
		if port > 0 {
			a["port"] = port
		}
		if description != "" {
			a["description"] = description
		}
		return e.action("services_create", a)
	case "update":
		if err := need(); err != nil {
			return err
		}
		a := map[string]any{"serviceId": rest[0]}
		if image != "" {
			a["image"] = image
		}
		if branch != "" {
			a["gitBranch"] = branch
		}
		if port > 0 {
			a["port"] = port
		}
		if name != "" {
			a["name"] = name
		}
		if description != "" {
			a["description"] = description
		}
		return e.action("services_update", a)
	case "delete", "rm":
		if err := need(); err != nil {
			return err
		}
		return e.action("services_delete", map[string]any{"serviceId": rest[0], "deleteVolumes": volumes})
	case "deploy", "start", "stop", "restart", "cancel", "rollback":
		if err := need(); err != nil {
			return err
		}
		if verb == "rollback" && deployment == "" {
			return errors.New("--deployment is required for rollback")
		}
		return e.action("services_lifecycle", map[string]any{"serviceId": rest[0], "action": verb, "deploymentId": deployment})
	default:
		return fmt.Errorf("unknown services subcommand %q", verb)
	}
}

const usageDeployments = `Usage: gopod deployments <list|logs> <id>

  list <serviceId>          Deployment history of a service
  logs <deploymentId>       Build and rollout log (secrets redacted)
`

func runDeployments(e *env, args []string) error {
	verb, rest := sub(args)
	switch verb {
	case "list", "ls":
		if err := requireArgs(rest, 1, "gopod deployments list <serviceId>"); err != nil {
			return err
		}
		return e.action("deployments_list", map[string]any{"serviceId": rest[0]})
	case "logs":
		if err := requireArgs(rest, 1, "gopod deployments logs <deploymentId>"); err != nil {
			return err
		}
		return e.action("deployment_logs", map[string]any{"deploymentId": rest[0]})
	default:
		return fmt.Errorf("unknown deployments subcommand %q (use list or logs)", verb)
	}
}

const usageLogs = `Usage: gopod logs <serviceId> [--tail N] [--journal] [--container name] [--follow]

Reads container stdout/stderr (default) or the systemd journal (--journal) of a
service. Secret values are redacted. --follow polls every 2 seconds; Ctrl+C stops.

Examples:
  gopod logs shop-web-1a2b3c --tail 200
  gopod logs shop-db-9f8e7d --journal --follow
`

func runLogs(e *env, args []string) error {
	var tail int
	var journal, follow bool
	var container string
	pos, err := subFlags("logs", args, func(fs *flag.FlagSet) {
		fs.IntVar(&tail, "tail", 200, "trailing lines")
		fs.BoolVar(&journal, "journal", false, "read systemd journal")
		fs.BoolVar(&follow, "follow", false, "keep polling")
		fs.BoolVar(&follow, "f", false, "keep polling")
		fs.StringVar(&container, "container", "", "container name or id")
	})
	if err != nil {
		return err
	}
	if err := requireArgs(pos, 1, "gopod logs <serviceId>"); err != nil {
		return err
	}
	source := "container"
	if journal {
		source = "journal"
	}
	fetch := func(n int) (string, error) {
		res, err := e.client.Action("service_logs", map[string]any{"serviceId": pos[0], "source": source, "tail": n, "containerId": container})
		if err != nil {
			return "", err
		}
		m, _ := res.(map[string]any)
		s, _ := m["logs"].(string)
		return s, nil
	}
	text, err := fetch(tail)
	if err != nil {
		return err
	}
	if e.g.json && !follow {
		printJSON(e.out, map[string]any{"serviceId": pos[0], "source": source, "logs": text})
		return nil
	}
	fmt.Fprint(e.out, ensureNewline(text))
	if !follow {
		return nil
	}
	last := lastLine(text)
	for {
		time.Sleep(2 * time.Second)
		next, err := fetch(200)
		if err != nil {
			fmt.Fprintln(e.errOut, "warning:", err)
			continue
		}
		fmt.Fprint(e.out, newSince(next, last))
		if l := lastLine(next); l != "" {
			last = l
		}
	}
}

func ensureNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func newSince(next, last string) string {
	if last == "" {
		return ensureNewline(next)
	}
	lines := strings.Split(strings.TrimRight(next, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i] == last {
			if i == len(lines)-1 {
				return ""
			}
			return strings.Join(lines[i+1:], "\n") + "\n"
		}
	}
	return ensureNewline(next)
}

const usageEnv = `Usage: gopod env <list|set|remove|reveal> <serviceId> [args]

  list   <serviceId>                        Keys with secret values masked
  set    <serviceId> KEY=VALUE... [--secret] Add or update variables
  remove <serviceId> KEY...                 Remove variables
  reveal <serviceId> [KEY...]               Decrypt values (needs canRevealSecrets)

Changes apply on the next deploy.

Examples:
  gopod env set shop-api-1a2b3c LOG_LEVEL=debug
  gopod env set shop-api-1a2b3c DB_PASSWORD=s3cret --secret
`

func runEnv(e *env, args []string) error {
	var secret bool
	pos, err := subFlags("env", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&secret, "secret", false, "mark variables as secret")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
	if err := requireArgs(rest, 1, "gopod env "+verb+" <serviceId>"); err != nil {
		return err
	}
	svc := rest[0]
	switch verb {
	case "list", "ls":
		return e.action("env_list", map[string]any{"serviceId": svc})
	case "set":
		if len(rest) < 2 {
			return errors.New("provide at least one KEY=VALUE")
		}
		var upsert []map[string]any
		for _, kv := range rest[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || strings.TrimSpace(k) == "" {
				return fmt.Errorf("invalid assignment %q (expected KEY=VALUE)", kv)
			}
			upsert = append(upsert, map[string]any{"key": k, "value": v, "secret": secret})
		}
		return e.action("env_set", map[string]any{"serviceId": svc, "upsert": upsert})
	case "remove", "rm", "unset":
		if len(rest) < 2 {
			return errors.New("provide at least one KEY")
		}
		return e.action("env_set", map[string]any{"serviceId": svc, "remove": rest[1:]})
	case "reveal":
		return e.action("env_reveal", map[string]any{"serviceId": svc, "keys": rest[1:]})
	default:
		return fmt.Errorf("unknown env subcommand %q", verb)
	}
}

const usageQuadlet = `Usage: gopod quadlet <subcommand> [args]

  status   <serviceId>       systemd supervision state of the unit
  preview  <serviceId>       Generated unit files
  validate <file.container>  Validate a local Quadlet unit file
  promote  <serviceId>       Run the service under systemd Quadlet
  demote   <serviceId>       Return to the previous runtime (lossless)
  reload                     systemctl --user daemon-reload
`

func runQuadlet(e *env, args []string) error {
	verb, rest := sub(args)
	switch verb {
	case "reload":
		return e.action("quadlet_lifecycle", map[string]any{"action": "reload"})
	case "status", "promote", "demote":
		if err := requireArgs(rest, 1, "gopod quadlet "+verb+" <serviceId>"); err != nil {
			return err
		}
		return e.action("quadlet_lifecycle", map[string]any{"action": verb, "serviceId": rest[0]})
	case "preview":
		if err := requireArgs(rest, 1, "gopod quadlet preview <serviceId>"); err != nil {
			return err
		}
		return e.action("quadlet_preview_validate", map[string]any{"mode": "preview", "serviceId": rest[0]})
	case "validate":
		if err := requireArgs(rest, 1, "gopod quadlet validate <file>"); err != nil {
			return err
		}
		data, err := os.ReadFile(rest[0]) //nolint:gosec // user-supplied local file to validate
		if err != nil {
			return err
		}
		return e.action("quadlet_preview_validate", map[string]any{"mode": "validate", "content": string(data)})
	default:
		return fmt.Errorf("unknown quadlet subcommand %q", verb)
	}
}
