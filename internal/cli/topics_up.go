package cli

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	hiok "github.com/HIOK-Official/hiok-sdk/go"
)

// From code to a running web app, without a Dockerfile: look at the folder, write the Dockerfile that fits, build and push the
// image, and make the container app or roll it onto the new image. Whoever wants to change the Dockerfile prints it and keeps it.

// recipe is what the folder of a web app turned out to be.
type recipe struct {
	Runtime    string
	Why        string // what it was recognised by
	Dockerfile string
}

const upPort = 8080

func has(dir, name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }

func readText(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return string(b)
}

func first(dir, pattern string) string {
	found, _ := filepath.Glob(filepath.Join(dir, pattern))
	if len(found) == 0 {
		return ""
	}
	return filepath.Base(found[0])
}

var runtimes = []string{"node", "static", "python", "dotnet", "go", "java", "php"}

func detectRuntime(dir string) (string, string) {
	switch {
	case has(dir, "package.json"):
		return "node", "package.json"
	case has(dir, "requirements.txt"):
		return "python", "requirements.txt"
	case has(dir, "pyproject.toml"):
		return "python", "pyproject.toml"
	case first(dir, "*.csproj") != "":
		return "dotnet", first(dir, "*.csproj")
	case has(dir, "go.mod"):
		return "go", "go.mod"
	case has(dir, "pom.xml"):
		return "java", "pom.xml"
	case has(dir, "composer.json"):
		return "php", "composer.json"
	case has(dir, "index.php"):
		return "php", "index.php"
	case has(dir, "index.html"):
		return "static", "index.html"
	}
	return "", ""
}

// shellCommand is a command line in the JSON form of CMD, run by a shell so that $PORT counts.
func shellCommand(line string) string {
	b, _ := json.Marshal(line)
	return strings.NewReplacer(`\u0026`, "&", `\u003c`, "<", `\u003e`, ">").Replace(fmt.Sprintf(`CMD ["sh", "-c", %s]`, b))
}

const staticServer = `RUN printf 'server {\n  listen 8080;\n  root /usr/share/nginx/html;\n  location / { try_files $uri $uri/ /index.html; }\n  location = /index.html { add_header Cache-Control no-cache; }\n}\n' > /etc/nginx/conf.d/default.conf
EXPOSE 8080
`

// webRecipe writes the Dockerfile for a folder. build and start replace what would be guessed.
func webRecipe(dir, runtime, build, start string) (recipe, error) {
	why := "--runtime"
	if runtime == "" {
		if runtime, why = detectRuntime(dir); runtime == "" {
			return recipe{}, fmt.Errorf("%s holds nothing I know how to run (package.json, requirements.txt, pyproject.toml, *.csproj, go.mod, pom.xml, composer.json, index.html); say it with --runtime %s, or add a Dockerfile", dir, strings.Join(runtimes, "|"))
		}
	}
	r := recipe{Runtime: runtime, Why: why}
	switch runtime {
	case "static":
		r.Dockerfile = "FROM nginx:1.30-alpine\nCOPY . /usr/share/nginx/html\n" + staticServer

	case "node":
		var pkg struct {
			Scripts      map[string]string `json:"scripts"`
			Main         string            `json:"main"`
			Dependencies map[string]string `json:"dependencies"`
			Dev          map[string]string `json:"devDependencies"`
		}
		if text := readText(dir, "package.json"); text != "" {
			if err := json.Unmarshal([]byte(strings.TrimPrefix(text, "\ufeff")), &pkg); err != nil {
				return r, fmt.Errorf("package.json cannot be read: %w", err)
			}
		}
		install, prune, runner := "npm install --no-audit --no-fund", "npm prune --omit=dev --no-audit --no-fund", "npm"
		switch {
		case has(dir, "pnpm-lock.yaml"):
			install, prune, runner = "npm install -g pnpm@10 && pnpm install --frozen-lockfile", "pnpm prune --prod", "pnpm"
		case has(dir, "yarn.lock"):
			install, prune, runner = "npm install -g yarn@1 && yarn install --frozen-lockfile", "yarn install --production --ignore-scripts --prefer-offline", "yarn"
		case has(dir, "package-lock.json"):
			install = "npm ci --no-audit --no-fund"
		}
		if build == "" && pkg.Scripts["build"] != "" {
			build = runner + " run build"
		}
		base := "FROM node:26-alpine AS build\nWORKDIR /app\nCOPY package*.json pnpm-lock.yam[l] yarn.loc[k] .npmr[c] ./\nRUN " + install + "\nCOPY . .\n"
		if build != "" {
			base += "RUN " + build + "\n"
		}
		// A page that is built and then only handed out: no program of its own has to run. A start script that only calls the tool's development server is none.
		dev := regexp.MustCompile(`\b(vite|ng serve|react-scripts start|webpack(-dev-server| serve)|parcel)\b`)
		server := start != "" || (pkg.Scripts["start"] != "" && !dev.MatchString(pkg.Scripts["start"])) || (build == "" && (pkg.Main != "" || has(dir, "server.js") || has(dir, "index.js") || has(dir, "app.js")))
		if !server {
			if build == "" {
				return r, fmt.Errorf("package.json has neither a \"start\" nor a \"build\" script; add one, or say how to start it with --start")
			}
			r.Runtime, r.Why = "node, then static files", why+" with a build and no server"
			r.Dockerfile = base + `RUN set -e; for d in $(find dist build out public www -maxdepth 4 -name index.html -not -path '*/node_modules/*' 2>/dev/null | awk -F/ '{print NF, $0}' | sort -n | cut -d' ' -f2-); do cp -r "$(dirname "$d")" /site; break; done; test -f /site/index.html || { echo "The build left no index.html in dist, build, out, public or www."; exit 1; }

FROM nginx:1.30-alpine
COPY --from=build /site /usr/share/nginx/html
` + staticServer
			return r, nil
		}
		if start == "" {
			switch {
			case pkg.Scripts["start"] != "":
				start = "exec " + runner + " start"
			case pkg.Main != "":
				start = "exec node " + pkg.Main
			default:
				for _, f := range []string{"server.js", "index.js", "app.js"} {
					if has(dir, f) {
						start = "exec node " + f
						break
					}
				}
			}
		}
		r.Dockerfile = base + "RUN " + prune + " || true\n\nFROM node:26-alpine\nWORKDIR /app\nENV NODE_ENV=production PORT=8080\nCOPY --from=build --chown=node:node /app ./\nUSER node\nEXPOSE 8080\n" + shellCommand(start) + "\n"

	case "python":
		packages := "RUN pip install --no-cache-dir -r requirements.txt"
		copyFirst := "COPY requirements.txt ./\n" + packages + "\nCOPY . .\n"
		if !has(dir, "requirements.txt") {
			copyFirst = "COPY . .\nRUN pip install --no-cache-dir .\n"
		}
		wanted := strings.ToLower(readText(dir, "requirements.txt") + readText(dir, "pyproject.toml"))
		extra := ""
		if start == "" {
			start, extra = pythonStart(dir, wanted)
			if start == "" {
				return r, fmt.Errorf("I found no FastAPI, Flask or Django app in main.py, app.py, wsgi.py or manage.py; say how to start it with --start, for example --start \"uvicorn shop.main:app --host 0.0.0.0 --port 8080\"")
			}
		}
		if extra != "" {
			extra = "RUN pip install --no-cache-dir " + extra + "\n"
		}
		if build != "" {
			extra += "RUN " + build + "\n"
		}
		r.Dockerfile = "FROM python:3.15-slim\nWORKDIR /app\nENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 PORT=8080\n" + copyFirst + extra + "RUN useradd --system --uid 10001 app\nUSER app\nEXPOSE 8080\n" + shellCommand(start) + "\n"

	case "dotnet":
		project := first(dir, "*.csproj")
		if project == "" {
			return r, fmt.Errorf("there is no .csproj in %s", dir)
		}
		version, name := dotnetProject(readText(dir, project), strings.TrimSuffix(project, ".csproj"))
		if start == "" {
			start = "exec dotnet " + quoteShell(name+".dll")
		}
		r.Dockerfile = fmt.Sprintf("FROM mcr.microsoft.com/dotnet/sdk:%[1]s AS build\nWORKDIR /src\nCOPY . .\nRUN dotnet publish %[2]s -c Release -o /app\n\nFROM mcr.microsoft.com/dotnet/aspnet:%[1]s\nWORKDIR /app\nENV ASPNETCORE_HTTP_PORTS=8080 PORT=8080\nCOPY --from=build /app ./\nUSER app\nEXPOSE 8080\n%[3]s\n", version, quoteShell(project), shellCommand(start))

	case "go":
		where := "."
		if !has(dir, "main.go") {
			if found, _ := filepath.Glob(filepath.Join(dir, "cmd", "*", "main.go")); len(found) == 1 {
				where = "./cmd/" + filepath.Base(filepath.Dir(found[0]))
			}
		}
		if build == "" {
			build = "CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/app " + where
		}
		if start == "" {
			start = "exec ./app"
		}
		r.Dockerfile = "FROM golang:1.27-alpine AS build\nWORKDIR /src\nCOPY . .\nRUN " + build + "\n\nFROM alpine:3.24\nRUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app\nWORKDIR /app\nENV PORT=8080\nCOPY --from=build /src ./\nCOPY --from=build /out/app ./app\nUSER app\nEXPOSE 8080\n" + shellCommand(start) + "\n"

	case "java":
		if start == "" {
			start = "exec java -jar app.jar --server.port=8080"
		}
		if build == "" {
			build = "mvn -q -B package -DskipTests"
		}
		r.Dockerfile = "FROM maven:3.9-eclipse-temurin-25 AS build\nWORKDIR /src\nCOPY . .\nRUN " + build + " && cp $(ls -S target/*.jar | grep -v -e sources -e javadoc -e original | head -1) /app.jar\n\nFROM eclipse-temurin:25-jre\nWORKDIR /app\nENV PORT=8080\nCOPY --from=build /app.jar ./\nRUN useradd --system --uid 10001 app\nUSER app\nEXPOSE 8080\n" + shellCommand(start) + "\n"

	case "php":
		root := ""
		if has(dir, "public/index.php") {
			root = "/public"
		}
		install := ""
		if has(dir, "composer.json") {
			install = "COPY --from=composer:2 /usr/bin/composer /usr/bin/composer\nRUN apt-get update && apt-get install -y --no-install-recommends unzip && rm -rf /var/lib/apt/lists/* && composer install --no-dev --no-interaction --optimize-autoloader\n"
		}
		if build != "" {
			install += "RUN " + build + "\n"
		}
		r.Dockerfile = "FROM php:8.5-apache\nRUN a2enmod rewrite && sed -i 's/Listen 80$/Listen 8080/' /etc/apache2/ports.conf && sed -i -e 's/:80>/:8080>/' -e 's#/var/www/html#/var/www/html" + root + "#' /etc/apache2/sites-available/000-default.conf\nWORKDIR /var/www/html\nCOPY . .\n" + install + "RUN chown -R www-data:www-data /var/www/html\nEXPOSE 8080\n"
		if start != "" {
			r.Dockerfile += shellCommand(start) + "\n"
		}

	default:
		return r, fmt.Errorf("--runtime is one of %s", strings.Join(runtimes, ", "))
	}
	return r, nil
}

var (
	pyApp     = regexp.MustCompile(`(?m)^([A-Za-z_]\w*)\s*(?::[^=\n]+)?=\s*(FastAPI|Flask|Starlette|Quart)\s*\(`)
	pyFactory = regexp.MustCompile(`(?m)^def\s+(create_app)\s*\(`)
	djangoSet = regexp.MustCompile(`DJANGO_SETTINGS_MODULE['"]\s*,\s*['"]([\w.]+)\.settings`)
)

// pythonStart finds the app in the usual files, and the server it needs if the project does not bring one.
func pythonStart(dir, wanted string) (start, extra string) {
	if text := readText(dir, "manage.py"); text != "" {
		if m := djangoSet.FindStringSubmatch(text); m != nil {
			if !strings.Contains(wanted, "gunicorn") {
				extra = "gunicorn"
			}
			return "python manage.py migrate --noinput; exec gunicorn " + m[1] + ".wsgi --bind 0.0.0.0:$PORT", extra
		}
	}
	for _, file := range []string{"main.py", "app.py", "server.py", "api.py", "wsgi.py", "src/main.py", "app/main.py"} {
		text := readText(dir, file)
		module := strings.ReplaceAll(strings.TrimSuffix(file, ".py"), "/", ".")
		if m := pyApp.FindStringSubmatch(text); m != nil {
			if m[2] == "Flask" {
				if !strings.Contains(wanted, "gunicorn") {
					extra = "gunicorn"
				}
				return "exec gunicorn " + module + ":" + m[1] + " --bind 0.0.0.0:$PORT", extra
			}
			if !strings.Contains(wanted, "uvicorn") && !strings.Contains(wanted, "fastapi[standard]") {
				extra = "uvicorn"
			}
			return "exec uvicorn " + module + ":" + m[1] + " --host 0.0.0.0 --port $PORT", extra
		}
		if m := pyFactory.FindStringSubmatch(text); m != nil && strings.Contains(wanted, "flask") {
			if !strings.Contains(wanted, "gunicorn") {
				extra = "gunicorn"
			}
			return "exec gunicorn '" + module + ":" + m[1] + "()' --bind 0.0.0.0:$PORT", extra
		}
	}
	return "", ""
}

func dotnetProject(text, name string) (version, assembly string) {
	var p struct {
		Groups []struct {
			Framework  string `xml:"TargetFramework"`
			Frameworks string `xml:"TargetFrameworks"`
			Assembly   string `xml:"AssemblyName"`
		} `xml:"PropertyGroup"`
	}
	_ = xml.Unmarshal([]byte(strings.TrimPrefix(text, "\ufeff")), &p)
	version, assembly = "11.0", name
	for _, g := range p.Groups {
		if m := regexp.MustCompile(`net(\d+\.\d+)`).FindStringSubmatch(firstNonEmpty(g.Framework, g.Frameworks)); m != nil {
			version = m[1]
		}
		if g.Assembly != "" && !strings.Contains(g.Assembly, "$(") {
			assembly = g.Assembly
		}
	}
	return
}

// withBuildValues lets the commands of the first part of the Dockerfile read these values. Only their names stand in it.
func withBuildValues(dockerfile string, values []string) string {
	args := ""
	for _, v := range values {
		name, _, _ := strings.Cut(v, "=")
		if regexp.MustCompile(`^[A-Za-z_]\w*$`).MatchString(name) {
			args += "ARG " + name + "\n"
		}
	}
	first, rest, ok := strings.Cut(dockerfile, "\n")
	if args == "" || !ok {
		return dockerfile
	}
	return first + "\n" + args + rest
}

func quoteShell(s string) string {
	if regexp.MustCompile(`^[\w./-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// What never belongs in the image. A .dockerignore of the project counts instead.
const upIgnore = ".git\n.github\n.azuredevops\nnode_modules\n**/node_modules\nbin\nobj\n**/bin\n**/obj\n.venv\nvenv\n**/__pycache__\n.env\n.env.*\n*.pem\n*.key\n.vs\n.vscode\n.idea\ntarget\n.angular\n.next/cache\n"

func appUpCommands() []Command {
	var source, runtime, build, start, registry, repo, tag, environment, region string
	var port int
	var cpu, ram float64
	var envs, buildEnvs multiFlag
	var wait time.Duration
	var show bool
	return []Command{{
		Name: "up", Summary: "From a folder of code to a running web app: builds the image, without a Dockerfile if there is none, and creates or updates the app",
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&source, "source", ".", "folder with the code")
			fs.StringVar(&runtime, "runtime", "", strings.Join(runtimes, ", ")+" (default: seen from the files)")
			fs.StringVar(&build, "build", "", "command that builds it (default: what is usual for the runtime)")
			fs.StringVar(&start, "start", "", "command that starts it; it has to listen on $PORT (8080)")
			fs.StringVar(&registry, "registry", "", "container registry for the image (default: your only one)")
			fs.StringVar(&repo, "repository", "", "repository in the registry (default: the app's name)")
			fs.StringVar(&tag, "tag", "", "tag (default: the commit, else the time)")
			fs.StringVar(&environment, "environment", "", "container app environment for a new app (name or id)")
			fs.StringVar(&region, "region", "", "region for a new app")
			fs.IntVar(&port, "port", 0, "port the app listens on (default: 8080, or EXPOSE of your own Dockerfile)")
			fs.Float64Var(&cpu, "cpu", 0, "vCPU (default: 0.5 for a new app, else unchanged)")
			fs.Float64Var(&ram, "memory", 0, "memory in GiB (default: 1 for a new app, else unchanged)")
			fs.Var(&envs, "env", "KEY=VALUE the running app reads (repeatable)")
			fs.Var(&buildEnvs, "build-env", "KEY=VALUE the build command reads, like VITE_API_URL=https://… (repeatable; it can be seen in the page, so no secrets)")
			fs.DurationVar(&wait, "wait", 5*time.Minute, "how long to wait until it answers (0: don't wait)")
			fs.BoolVar(&show, "print-dockerfile", false, "only print the Dockerfile that would be used")
		},
		Run: func(ctx context.Context, app *App, args []string) error {
			if len(args) != 1 && !show {
				return fmt.Errorf("usage: hiok app up <app> [--source DIR] [--registry REGISTRY] [--env K=V]")
			}
			info, err := os.Stat(source)
			if err != nil || !info.IsDir() {
				return fmt.Errorf("there is no folder %s", source)
			}
			own := has(source, "Dockerfile") && runtime == ""
			var r recipe
			if own {
				r = recipe{Runtime: "your Dockerfile", Why: "Dockerfile", Dockerfile: readText(source, "Dockerfile")}
			} else if r, err = webRecipe(source, runtime, build, start); err != nil {
				return err
			}
			if !own {
				r.Dockerfile = withBuildValues(r.Dockerfile, buildEnvs)
			}
			if show {
				fmt.Print(r.Dockerfile)
				return nil
			}
			name := strings.ToLower(args[0])
			app.Print.Message("%s: %s (recognised by %s)", name, r.Runtime, r.Why)

			if registry == "" {
				regs, err := listItems(app, ctx, "/api/container-registry")
				if err != nil {
					return err
				}
				if len(regs) != 1 {
					var names []string
					for _, x := range regs {
						names = append(names, str(x, "registryName", "name"))
					}
					return fmt.Errorf("say which container registry takes the image with --registry (you have: %s)", firstNonEmpty(strings.Join(names, ", "), "none yet"))
				}
				registry = str(regs[0], "id")
			}
			if tag == "" {
				if tag = firstNonEmpty(os.Getenv("GITHUB_SHA"), os.Getenv("BUILD_SOURCEVERSION"), os.Getenv("CI_COMMIT_SHA")); len(tag) >= 12 {
					tag = tag[:12]
				} else {
					tag = time.Now().UTC().Format("20060102-150405")
				}
			}
			server, user, pass, err := registryCredentials(app, ctx, registry)
			if err != nil {
				return err
			}
			image := fmt.Sprintf("%s/%s:%s", server, firstNonEmpty(repo, name), tag)
			if err := run(pass, "docker", "login", server, "-u", user, "--password-stdin"); err != nil {
				return err
			}
			bargs := []string{"build", "-t", image, "--platform", "linux/amd64"}
			for _, e := range buildEnvs {
				bargs = append(bargs, "--build-arg", e)
			}
			if !own {
				tmp, err := os.MkdirTemp("", "hiok-up-")
				if err != nil {
					return err
				}
				defer os.RemoveAll(tmp)
				file := filepath.Join(tmp, "Dockerfile")
				if err := os.WriteFile(file, []byte(r.Dockerfile), 0o600); err != nil {
					return err
				}
				if !has(source, ".dockerignore") {
					if err := os.WriteFile(file+".dockerignore", []byte(upIgnore), 0o600); err != nil {
						return err
					}
				}
				bargs = append(bargs, "-f", file)
			}
			if err := run("", "docker", append(bargs, source)...); err != nil {
				return err
			}
			if err := run("", "docker", "push", image); err != nil {
				return err
			}
			setOutput("image", image, false)
			if port == 0 {
				port = upPort
				if own {
					if m := regexp.MustCompile(`(?mi)^\s*EXPOSE\s+(\d+)`).FindAllStringSubmatch(r.Dockerfile, -1); m != nil {
						port = atoi(m[len(m)-1][1])
					}
				}
			}

			target, err := findApp(ctx, app, name)
			if err != nil {
				return err
			}
			if target != nil {
				return rollApp(ctx, app, target, image, port, cpu, ram, envs, wait)
			}
			if environment != "" && !isGUID(environment) {
				if environment, err = idOf(app, ctx, "/api/ContainerApp/environments", "container app environment", environment); err != nil {
					return err
				}
			}
			if cpu == 0 {
				cpu = 0.5
			}
			if ram == 0 {
				ram = 1
			}
			app.Print.Message("Creating %s…", name)
			made, err := app.Client.CreateContainerApp(ctx, hiok.CreateContainerAppRequest{
				Name: name, Image: image, Region: app.Region(region), EnvironmentID: environment, TargetPort: port, VCpu: cpu, RamGb: ram, ExternalIngress: true, Environment: splitKeyValues(envs),
			})
			if err != nil {
				return err
			}
			address := appURL(made)
			for deadline := time.Now().Add(wait); address == "" && time.Now().Before(deadline); time.Sleep(3 * time.Second) {
				if target, err = findApp(ctx, app, name); err == nil && target != nil {
					address = appURL(target)
				}
			}
			setOutput("url", address, false)
			app.Print.Message("%s runs at %s", name, address)
			return nil
		},
	}}
}

func findApp(ctx context.Context, app *App, ref string) (map[string]any, error) {
	apps, err := listItems(app, ctx, "/api/ContainerApp")
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if strings.EqualFold(str(a, "id"), ref) || strings.EqualFold(str(a, "name"), ref) {
			return a, nil
		}
	}
	return nil, nil
}

// appURL is the address of an app with its https in front.
func appURL(m map[string]any) string {
	host := str(m, "url", "defaultHostname", "fqdn", "hostname")
	if host == "" || strings.Contains(host, "://") {
		return host
	}
	return "https://" + path.Clean(host)
}
