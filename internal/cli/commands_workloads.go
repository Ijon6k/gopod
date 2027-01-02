package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const usageProjects = `Usage: gopod projects <list|get|create|update|delete|env> [args]

  list                                    List accessible projects
  get <projectId>                         Show a project with services and domains
  create <name> [--id slug] [--description text]
  update <projectId> [--name n] [--description text]
  delete <projectId>                      Delete an empty project
  env get <projectId>                     Show shared project environment variables
  env set <projectId> [--file .env | KEY=VAL ...]
                                          Set shared project environment variables

Examples:
  gopod projects list
  gopod projects create "Web Shop" --id shop
  gopod projects update shop --description "Public storefront"
  gopod projects env get shop
  gopod projects env set shop --file .env.shared
`

func runProjects(e *env, args []string) error {
	var id, name, desc, envFile string
	pos, err := subFlags("projects", args, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "project slug")
		fs.StringVar(&name, "name", "", "project name")
		fs.StringVar(&desc, "description", "", "description")
		fs.StringVar(&envFile, "file", "", "path to .env file for env set")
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
	case "update":
		if err := requireArgs(rest, 1, "gopod projects update <projectId> [--name n] [--description text]"); err != nil {
			return err
		}
		a := map[string]any{"projectId": rest[0]}
		if name != "" {
			a["name"] = name
		}
		if desc != "" {
			a["description"] = desc
		}
		return e.action("projects_update", a)
	case "delete", "rm":
		if err := requireArgs(rest, 1, "gopod projects delete <projectId>"); err != nil {
			return err
		}
		return e.action("projects_delete", map[string]any{"projectId": rest[0]})
	case "env":
		subverb, srest := sub(rest)
		switch subverb {
		case "get", "show", "":
			if err := requireArgs(srest, 1, "gopod projects env get <projectId>"); err != nil {
				return err
			}
			return e.action("projects_env_get", map[string]any{"projectId": srest[0]})
		case "set":
			if err := requireArgs(srest, 1, "gopod projects env set <projectId> [--file .env | KEY=VAL ...]"); err != nil {
				return err
			}
			pid := srest[0]
			payload := map[string]any{"projectId": pid}
			if envFile != "" {
				raw, err := os.ReadFile(envFile)
				if err != nil {
					return fmt.Errorf("read env file: %w", err)
				}
				payload["envRaw"] = string(raw)
			} else {
				var lines []string
				for _, kv := range srest[1:] {
					if !strings.Contains(kv, "=") {
						return fmt.Errorf("invalid env entry %q (expected KEY=VALUE)", kv)
					}
					lines = append(lines, kv)
				}
				if len(lines) == 0 {
					return errors.New("provide --file <.env> or one or more KEY=VALUE arguments")
				}
				payload["envRaw"] = strings.Join(lines, "\n")
			}
			return e.action("projects_env_set", payload)
		default:
			return fmt.Errorf("unknown projects env subcommand %q", subverb)
		}
	default:
		return fmt.Errorf("unknown projects subcommand %q", verb)
	}
}

const usageServices = `Usage: gopod services <subcommand> [args] [flags]

  list [--project id]                     List services
  get <serviceId>                         Show service configuration (secrets masked)
  create --project id --name n --type t [flags]
  update <serviceId> [flags]
  delete <serviceId> [--volumes]          Delete a service (optionally its volumes)
  deploy <serviceId> [--image img] [--ref ref] [--commit sha]
  start|stop|restart <serviceId>          Control the running workload
  cancel <serviceId> [--deployment id]    Cancel an in-flight deployment
  rollback <serviceId> --deployment id    Roll back to a previous deployment
  validate [file] [--service id] [--type auto|compose|quadlet|kubernetes]
  diagnose <serviceId>                    Runtime, network, and deployment diagnosis
  exec <serviceId> [--container c] [--timeout N] -- <command...>
  schedules list <serviceId>              List scheduled cron jobs
  schedules create <serviceId> --name n --cron expr [--container c] [--timeout N] -- <command...>
  schedules update <serviceId> --schedule id [--name n] [--cron expr] [--enabled|--disabled] [-- <command...>]
  schedules delete <serviceId> --schedule id
  schedules run <serviceId> --schedule id

Create/update source flags:
  --source-type t --image img --git-repo url --branch b --github-app id
  --github-owner owner --github-repo repo --compose-path path
  --compose-file path --quadlet-file path --dockerfile-path path
  --git-credential id --ssh-key id --build-type t --build-path path
  --publish-dir dir --install-cmd cmd --build-cmd cmd --start-cmd cmd
  --command cmd --entrypoint ep --spa-output --auto-deploy
  --port N --host-port N --runtime-target standalone|pod|quadlet

Types: application, compose, database, quadlet, pod

Examples:
  gopod services list --project shop
  gopod services create --project shop --name web --type application --image nginx:alpine --port 80
  gopod services create --project shop --name stack --type compose --compose-file compose.yaml
  gopod services deploy shop-web-1a2b3c
  gopod services exec shop-web-1a2b3c -- ls -la /app
  gopod services validate compose.yaml --type compose
`

func runServices(e *env, args []string) error {
	head, execTail := splitAtDoubleDash(args)
	var project, name, typ, image, gitRepo, source, sourceType, branch, description, deployment string
	var imageRef, commit, runtimeTarget string
	var githubApp, githubOwner, githubRepo, composePath, composeFile, composeYaml, quadletFile, quadletConfig string
	var dockerfilePath, gitCredential, sshKey, buildType, buildPath, publishDir string
	var installCmd, buildCmd, startCmd, command, entrypoint string
	var validateFile, container, cronExpr, scheduleID string
	var port, hostPort, timeout int
	var volumes, spaOutput, autoDeploy, noEnv, schedEnabled, schedDisabled bool
	var fs *flag.FlagSet
	pos, err := subFlags("services", head, func(f *flag.FlagSet) {
		fs = f
		f.StringVar(&project, "project", "", "project id")
		f.StringVar(&name, "name", "", "service name")
		f.StringVar(&typ, "type", "", "service type")
		f.StringVar(&image, "image", "", "container image")
		f.StringVar(&sourceType, "source-type", "", "source type: image, git, or compose")
		f.StringVar(&source, "source", "", "git repository url")
		f.StringVar(&gitRepo, "git-repo", "", "git repository url")
		f.StringVar(&branch, "branch", "", "git branch")
		f.StringVar(&description, "description", "", "description")
		f.StringVar(&deployment, "deployment", "", "deployment id")
		f.StringVar(&imageRef, "ref", "", "git ref or image ref for deploy")
		f.StringVar(&commit, "commit", "", "git commit for deploy")
		f.StringVar(&runtimeTarget, "runtime-target", "", "runtime target: standalone, pod, quadlet")
		f.StringVar(&githubApp, "github-app", "", "GitHub App ID")
		f.StringVar(&githubOwner, "github-owner", "", "GitHub repository owner")
		f.StringVar(&githubRepo, "github-repo", "", "GitHub repository name")
		f.StringVar(&composePath, "compose-path", "", "relative compose file path")
		f.StringVar(&composeFile, "compose-file", "", "read inline Compose YAML from a local file or - for stdin")
		f.StringVar(&composeYaml, "compose-yaml", "", "inline Compose YAML content")
		f.StringVar(&quadletFile, "quadlet-file", "", "read inline Quadlet config from a local file or - for stdin")
		f.StringVar(&quadletConfig, "quadlet-config", "", "inline Quadlet config content")
		f.StringVar(&dockerfilePath, "dockerfile-path", "", "relative Dockerfile path")
		f.StringVar(&gitCredential, "git-credential", "", "Git token credential ID")
		f.StringVar(&sshKey, "ssh-key", "", "SSH key credential ID")
		f.StringVar(&buildType, "build-type", "", "build type")
		f.StringVar(&buildPath, "build-path", "", "relative build context path")
		f.StringVar(&publishDir, "publish-dir", "", "static publish directory")
		f.StringVar(&installCmd, "install-cmd", "", "install command")
		f.StringVar(&buildCmd, "build-cmd", "", "build command")
		f.StringVar(&startCmd, "start-cmd", "", "start command")
		f.StringVar(&command, "command", "", "command override")
		f.StringVar(&entrypoint, "entrypoint", "", "entrypoint override")
		f.StringVar(&validateFile, "file", "", "validate local manifest/unit file")
		f.StringVar(&container, "container", "", "container name or id for exec")
		f.IntVar(&port, "port", 0, "container port")
		f.IntVar(&hostPort, "host-port", 0, "host port mapping")
		f.IntVar(&timeout, "timeout", 20, "exec timeout seconds (15-30)")
		f.BoolVar(&volumes, "volumes", false, "also delete volumes")
		f.BoolVar(&spaOutput, "spa-output", false, "treat static output as SPA")
		f.BoolVar(&autoDeploy, "auto-deploy", false, "enable auto deploy on webhook")
		f.BoolVar(&noEnv, "no-env", false, "do not copy environment variables when cloning")
		f.StringVar(&cronExpr, "cron", "", "5-field cron expression for scheduled jobs")
		f.StringVar(&scheduleID, "schedule", "", "schedule ID for update/delete/run")
		f.BoolVar(&schedEnabled, "enabled", false, "enable schedule")
		f.BoolVar(&schedDisabled, "disabled", false, "disable schedule")
	})
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	verb, rest := sub(pos)
	need := func() error { return requireArgs(rest, 1, "gopod services "+verb+" <serviceId>") }
	buildPayload := func(includeID bool) (map[string]any, error) {
		a := map[string]any{}
		if includeID {
			a["serviceId"] = rest[0]
		}
		str := func(flagName, key, val string) {
			if val != "" || (includeID && set[flagName]) {
				a[key] = val
			}
		}
		if !includeID {
			str("", "projectId", project)
			str("", "type", typ)
		}
		str("name", "name", name)
		str("image", "image", image)
		str("source-type", "sourceType", sourceType)
		str("source", "source", source)
		str("git-repo", "gitRepo", gitRepo)
		str("branch", "gitBranch", branch)
		str("description", "description", description)
		str("runtime-target", "runtimeTarget", runtimeTarget)
		str("github-app", "githubAppId", githubApp)
		str("github-owner", "githubOwner", githubOwner)
		str("github-repo", "githubRepo", githubRepo)
		str("compose-path", "composePath", composePath)
		str("compose-yaml", "composeYaml", composeYaml)
		str("quadlet-config", "quadletConfig", quadletConfig)
		str("dockerfile-path", "dockerfilePath", dockerfilePath)
		str("git-credential", "gitCredentialId", gitCredential)
		str("ssh-key", "sshKeyId", sshKey)
		str("build-type", "buildType", buildType)
		str("build-path", "buildPath", buildPath)
		str("publish-dir", "publishDir", publishDir)
		str("install-cmd", "installCmd", installCmd)
		str("build-cmd", "buildCmd", buildCmd)
		str("start-cmd", "startCmd", startCmd)
		str("command", "command", command)
		str("entrypoint", "entrypoint", entrypoint)
		if composeFile != "" {
			content, err := readInput(composeFile)
			if err != nil {
				return nil, fmt.Errorf("read compose file: %w", err)
			}
			a["composeYaml"] = content
		}
		if quadletFile != "" {
			content, err := readInput(quadletFile)
			if err != nil {
				return nil, fmt.Errorf("read quadlet file: %w", err)
			}
			a["quadletConfig"] = content
		}
		if port > 0 {
			a["port"] = port
		}
		if hostPort > 0 {
			a["hostPort"] = hostPort
		}
		if set["spa-output"] {
			a["spaOutput"] = spaOutput
		}
		if set["auto-deploy"] {
			a["autoDeploy"] = autoDeploy
		}
		if !includeID {
			if _, ok := a["sourceType"]; !ok {
				if gitRepo != "" || source != "" || branch != "" || githubApp != "" {
					a["sourceType"] = "git"
				} else if image != "" {
					a["sourceType"] = "image"
				}
			}
		}
		return a, nil
	}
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
		a, err := buildPayload(false)
		if err != nil {
			return err
		}
		return e.action("services_create", a)
	case "update":
		if err := need(); err != nil {
			return err
		}
		a, err := buildPayload(true)
		if err != nil {
			return err
		}
		return e.action("services_update", a)
	case "delete", "rm":
		if err := need(); err != nil {
			return err
		}
		return e.action("services_delete", map[string]any{"serviceId": rest[0], "deleteVolumes": volumes})
	case "clone", "duplicate":
		if err := need(); err != nil {
			return err
		}
		a := map[string]any{"serviceId": rest[0], "copyEnv": !noEnv}
		if name != "" {
			a["name"] = name
		}
		if project != "" {
			a["targetProjectId"] = project
		}
		return e.action("services_clone", a)
	case "schedules":
		if len(rest) < 2 {
			return errors.New("usage: gopod services schedules <list|create|update|delete|run> <serviceId> [flags] [-- command...]")
		}
		subVerb := strings.ToLower(strings.TrimSpace(rest[0]))
		sid := rest[1]
		a := map[string]any{"action": subVerb, "serviceId": sid}
		if scheduleID != "" {
			a["scheduleId"] = scheduleID
		}
		if name != "" {
			a["name"] = name
		}
		if cronExpr != "" {
			a["cron"] = cronExpr
		}
		if container != "" {
			a["containerName"] = container
		}
		if set["timeout"] {
			a["timeoutSec"] = timeout
		}
		if len(execTail) > 0 {
			a["argv"] = execTail
		}
		if schedEnabled {
			a["enabled"] = true
		} else if schedDisabled {
			a["enabled"] = false
		}
		return e.action("services_schedules", a)
	case "deploy", "start", "stop", "restart", "cancel", "rollback":
		if err := need(); err != nil {
			return err
		}
		if verb == "rollback" && deployment == "" {
			return errors.New("--deployment is required for rollback")
		}
		a := map[string]any{"serviceId": rest[0], "action": verb, "deploymentId": deployment}
		if imageRef != "" {
			a["ref"] = imageRef
		}
		if commit != "" {
			a["commit"] = commit
		}
		return e.action("services_lifecycle", a)
	case "validate":
		vtype := typ
		if vtype == "" {
			vtype = "auto"
		}
		a := map[string]any{"type": vtype}
		sid := ""
		if len(rest) > 0 {
			sid = rest[0]
		}
		if validateFile != "" {
			content, err := readInput(validateFile)
			if err != nil {
				return fmt.Errorf("read manifest: %w", err)
			}
			a["content"] = content
		}
		if len(rest) > 0 && sid != "" {
			// Positional argument is either an existing service ID or a file path.
			if strings.Contains(sid, ".") || strings.Contains(sid, "/") {
				content, err := readInput(sid)
				if err != nil {
					return fmt.Errorf("read manifest: %w", err)
				}
				a["content"] = content
			} else {
				a["serviceId"] = sid
			}
		}
		if _, ok := a["content"]; !ok && a["serviceId"] == nil {
			return errors.New("provide a service ID, a local file, or --file")
		}
		return e.action("service_validate", a)
	case "diagnose":
		if err := need(); err != nil {
			return err
		}
		return e.action("service_diagnose", map[string]any{"serviceId": rest[0]})
	case "exec":
		if err := need(); err != nil {
			return err
		}
		argv := execTail
		if len(argv) == 0 {
			argv = rest[1:]
		}
		if len(argv) == 0 {
			return errors.New("provide a command: gopod services exec <serviceId> -- <command...>")
		}
		a := map[string]any{"serviceId": rest[0], "argv": argv, "timeoutSeconds": timeout}
		if container != "" {
			a["containerId"] = container
		}
		return e.action("container_exec", a)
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
  unit <serviceId> <unitName> (--file path | --content text) [--action upsert|delete]
                             Surgically upsert or delete one unit file in a bundle
`

func runQuadlet(e *env, args []string) error {
	var unitFile, unitContent, unitAction string
	pos, err := subFlags("quadlet", args, func(fs *flag.FlagSet) {
		fs.StringVar(&unitFile, "file", "", "local unit file for upsert")
		fs.StringVar(&unitContent, "content", "", "inline unit content for upsert")
		fs.StringVar(&unitAction, "action", "upsert", "unit action: upsert or delete")
	})
	if err != nil {
		return err
	}
	verb, rest := sub(pos)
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
	case "unit", "unit-edit", "edit":
		if err := requireArgs(rest, 2, "gopod quadlet unit <serviceId> <unitName> [--file path|--content text]"); err != nil {
			return err
		}
		a := map[string]any{"serviceId": rest[0], "unitName": rest[1], "action": unitAction}
		if unitFile != "" {
			data, err := readInput(unitFile)
			if err != nil {
				return err
			}
			a["content"] = data
		} else if unitContent != "" {
			a["content"] = unitContent
		}
		if unitAction == "upsert" && a["content"] == nil {
			return errors.New("--file or --content is required for upsert")
		}
		return e.action("quadlet_unit_edit", a)
	default:
		return fmt.Errorf("unknown quadlet subcommand %q", verb)
	}
}
