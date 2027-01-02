package cli

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	hiok "github.com/HIOK-Official/hiok-sdk/go"
)

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestWebRecipe: the right Dockerfile for what stands in the folder, and a plain refusal where nothing can be known.
func TestWebRecipe(t *testing.T) {
	for _, c := range []struct {
		name    string
		files   map[string]string
		runtime string
		start   string
		want    []string
		not     []string
		err     string
	}{
		{name: "a server in Node", files: map[string]string{"package.json": `{"scripts":{"start":"node server.js"}}`, "package-lock.json": "{}", "server.js": ""},
			want: []string{"npm ci", "FROM node:26-alpine\n", `CMD ["sh", "-c", "exec npm start"]`, "USER node"}, not: []string{"nginx", "run build"}},
		{name: "a server without a start script", files: map[string]string{"package.json": `{"main":"api.js"}`}, want: []string{"npm install", "exec node api.js"}},
		{name: "a page that is built", files: map[string]string{"package.json": `{"scripts":{"build":"vite build","start":"vite"}}`}, want: []string{"npm run build", "FROM nginx:1.30-alpine", "listen 8080"}, not: []string{"npm start"}},
		{name: "built and then run", files: map[string]string{"package.json": `{"scripts":{"build":"next build","start":"next start"}}`}, want: []string{"npm run build", "exec npm start"}, not: []string{"nginx"}},
		{name: "pnpm", files: map[string]string{"package.json": `{"scripts":{"start":"node ."}}`, "pnpm-lock.yaml": ""}, want: []string{"pnpm install --frozen-lockfile", "exec pnpm start"}},
		{name: "nothing to start", files: map[string]string{"package.json": `{}`}, err: "--start"},
		{name: "only pages", files: map[string]string{"index.html": "<h1>"}, want: []string{"FROM nginx:1.30-alpine\nCOPY . "}},
		{name: "FastAPI", files: map[string]string{"requirements.txt": "fastapi\n", "main.py": "from fastapi import FastAPI\nshop = FastAPI(title=\"x\")\n"}, want: []string{"pip install --no-cache-dir uvicorn", "exec uvicorn main:shop --host 0.0.0.0 --port $PORT"}},
		{name: "Flask with its own server", files: map[string]string{"requirements.txt": "flask\ngunicorn\n", "app.py": "app = Flask(__name__)\n"}, want: []string{"exec gunicorn app:app"}, not: []string{"dir gunicorn"}},
		{name: "Django", files: map[string]string{"requirements.txt": "django", "manage.py": `os.environ.setdefault('DJANGO_SETTINGS_MODULE', 'shop.settings')`}, want: []string{"gunicorn shop.wsgi"}},
		{name: "Python nobody can guess", files: map[string]string{"requirements.txt": ""}, err: "--start"},
		{name: "ASP.NET", files: map[string]string{"Shop.Api.csproj": `<Project Sdk="Microsoft.NET.Sdk.Web"><PropertyGroup><TargetFramework>net10.0</TargetFramework></PropertyGroup></Project>`}, want: []string{"dotnet/sdk:10.0", "dotnet/aspnet:10.0", "exec dotnet Shop.Api.dll"}},
		{name: "Go in cmd", files: map[string]string{"go.mod": "module x", "cmd/shop/main.go": "package main"}, want: []string{"-o /out/app ./cmd/shop"}},
		{name: "Maven", files: map[string]string{"pom.xml": "<project/>"}, want: []string{"mvn -q -B package", "eclipse-temurin:25-jre"}},
		{name: "PHP with a public folder", files: map[string]string{"composer.json": "{}", "public/index.php": "<?php"}, want: []string{"/var/www/html/public", "composer install --no-dev"}},
		{name: "a start command with signs", files: map[string]string{"package.json": `{}`}, start: `node a.js --x "1" && echo <ok>`, want: []string{`CMD ["sh", "-c", "node a.js --x \"1\" && echo <ok>"]`}},
		{name: "a runtime that is said", files: map[string]string{"package.json": `{}`, "index.html": ""}, runtime: "static", want: []string{"COPY . /usr/share/nginx/html"}, not: []string{"node"}},
		{name: "an unknown runtime", files: map[string]string{"index.html": ""}, runtime: "ruby", err: "--runtime is one of"},
		{name: "an empty folder", files: map[string]string{"notes.txt": ""}, err: "Dockerfile"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := webRecipe(folder(t, c.files), c.runtime, "", c.start)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("got %v, want an error about %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(r.Dockerfile, w) {
					t.Errorf("%q is missing in\n%s", w, r.Dockerfile)
				}
			}
			for _, w := range c.not {
				if strings.Contains(r.Dockerfile, w) {
					t.Errorf("%q should not stand in\n%s", w, r.Dockerfile)
				}
			}
		})
	}
}

// TestBuildValues: the build reads them, the running app does not, and no value stands in the Dockerfile.
func TestBuildValues(t *testing.T) {
	r, err := webRecipe(folder(t, map[string]string{"package.json": `{"scripts":{"build":"vite build"}}`}), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := withBuildValues(r.Dockerfile, []string{"VITE_API_URL=https://apis.example.com/shop", "not a name=1"})
	if !strings.HasPrefix(got, "FROM node:26-alpine AS build\nARG VITE_API_URL\nWORKDIR /app\n") || strings.Contains(got, "apis.example.com") || strings.Contains(got, "not a name") {
		t.Errorf("%s", got)
	}
}

// TestApimCommands: what a pipeline sends to the API, and that no secret stands in what is printed.
func TestApimCommands(t *testing.T) {
	type call struct {
		method, path string
		body         map[string]any
	}
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := call{method: r.Method, path: r.URL.Path}
		_ = json.Unmarshal(b, &c.body)
		if r.Method != "GET" {
			calls = append(calls, c)
		}
		w.Header().Set("Content-Type", "application/json")
		answer := map[string]string{
			"/api/apim/apis":                 `{"data":[{"id":"a1","name":"Shop","path":"shop"}]}`,
			"/api/apim/apis/a1/operations":   `{"data":[{"id":"o1","method":"GET","urlTemplate":"/orders/{id}"}]}`,
			"/api/apim/apis/a1/policies":     `{"data":[{"id":"p1","kind":"response","config":"{}","operationId":null},{"id":"p2","kind":"header","config":"{\"name\":\"X-A\"}","operationId":null}]}`,
			"/api/apim/products":             `{"data":[{"id":"g1","name":"Shop"}]}`,
			"/api/apim/named-values":         `{"data":[{"name":"token","secret":true,"value":null,"usedBy":["x"]}]}`,
			"/api/apim/subscriptions":        `{"data":[{"id":"s1","name":"web","state":"active","primaryKey":"verysecret"}]}`,
			"/api/apim/apis/import":          `{"message":"ok","data":{"api":{"id":"a1","path":"shop","url":"https://x/shop"}}}`,
			"/api/apim/named-values/backend": `{"message":"Saved."}`,
		}[r.URL.Path]
		if answer == "" {
			answer = `{"data":{"id":"new"}}`
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()

	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		app := &App{Client: hiok.New(srv.URL, "token"), Config: &Config{Token: "token"}, Print: Printer{Out: &out}, Program: "hiok"}
		for _, c := range apimTopic().Commands {
			if c.Name != args[0] {
				continue
			}
			fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
			if c.Flags != nil {
				c.Flags(fs)
			}
			rest, err := parseInterleaved(fs, args[1:])
			if err == nil {
				err = c.Run(context.Background(), app, rest)
			}
			if err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			return out.String()
		}
		t.Fatalf("there is no command %s", args[0])
		return ""
	}
	last := func() call { return calls[len(calls)-1] }

	t.Setenv("VALUE", "https://shop-2.example.com")
	run("value-set", "backend", "--from-env", "VALUE", "--secret")
	if c := last(); c.method != "PUT" || c.path != "/api/apim/named-values/backend" || c.body["value"] != "https://shop-2.example.com" || c.body["secret"] != true {
		t.Errorf("value-set sent %+v", c)
	}
	// Without --secret the kind of the value is not touched: a secret one stays secret.
	run("value-set", "backend", "--value", "x")
	if _, said := last().body["secret"]; said {
		t.Errorf("value-set says something about secret that nobody asked for: %+v", last())
	}
	doc := filepath.Join(t.TempDir(), "openapi.yaml")
	_ = os.WriteFile(doc, []byte("openapi: 3.1.0\n"), 0o644)
	run("import", "shop", "--file", doc, "--backend", "{{backend}}")
	if c := last(); c.path != "/api/apim/apis/import" || c.body["document"] != "openapi: 3.1.0\n" || c.body["backendUrl"] != "{{backend}}" || c.body["path"] != "shop" {
		t.Errorf("import sent %+v", c)
	}
	run("policy-set", "shop", "response", "--config", `{"status":200}`)
	if c := last(); c.method != "PUT" || c.path != "/api/apim/policies/p1" {
		t.Errorf("a policy that is there is changed, not added a second time: %+v", c)
	}
	run("policy-set", "shop", "header", "--config", `{"name":"X-B","value":"1"}`)
	if c := last(); c.method != "POST" || c.path != "/api/apim/apis/a1/policies" {
		t.Errorf("another header is a policy of its own: %+v", c)
	}
	run("policy-set", "shop", "response", "--operation", "get /orders/{id}", "--config", `{}`)
	if c := last(); c.method != "POST" || c.body["operationId"] != "o1" {
		t.Errorf("a policy of one operation: %+v", c)
	}
	run("product-set", "shop", "--apis", "shop")
	if c := last(); c.method != "PUT" || c.path != "/api/apim/products/g1" {
		t.Errorf("product-set sent %+v", c)
	}
	if text := run("key", "web"); strings.Contains(text, "verysecret") || !strings.Contains(text, "web") {
		t.Errorf("the key stands in the log: %s", text)
	}
	if text := run("key", "web", "--show-key"); !strings.Contains(text, "verysecret") {
		t.Errorf("--show-key shows nothing: %s", text)
	}
	if text := run("values"); !strings.Contains(text, "(secret)") {
		t.Errorf("values: %s", text)
	}
}

// TestCopyToMachine: what is packed here is what lies there, whoever's folder it is, and no folder is emptied by mistake.
func TestCopyToMachine(t *testing.T) {
	from := folder(t, map[string]string{"app.js": "1", "web/index.html": "<h1>", "web/it's here.txt": "x"})
	_ = os.Chmod(filepath.Join(from, "app.js"), 0o755)
	to := filepath.Join(t.TempDir(), "srv", "my shop")
	for _, clean := range []bool{false, true} {
		command, err := unpackCommand(to, clean)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", command)
		in, _ := cmd.StdinPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		files, _, err := pack(in, from)
		in.Close()
		if werr := cmd.Wait(); err != nil || werr != nil || files != 3 {
			t.Fatalf("%v %v, %d files", err, werr, files)
		}
		if b, err := os.ReadFile(filepath.Join(to, "web", "it's here.txt")); err != nil || string(b) != "x" {
			t.Fatalf("%q %v", b, err)
		}
		if info, err := os.Stat(filepath.Join(to, "app.js")); err != nil || info.Mode().Perm()&0o100 == 0 {
			t.Fatalf("app.js can no longer be run: %v", err)
		}
		_, err = os.Stat(filepath.Join(to, "old.txt"))
		if clean != os.IsNotExist(err) && clean {
			t.Fatalf("with --clean the old file should be gone: %v", err)
		}
		_ = os.WriteFile(filepath.Join(to, "old.txt"), nil, 0o644)
	}
	for _, c := range []struct {
		folder string
		clean  bool
	}{{"shop", false}, {"/", false}, {"/srv/../..", false}, {"~/../x", false}, {"/etc", true}, {"~", true}, {"/srv/..", true}} {
		if got, err := unpackCommand(c.folder, c.clean); err == nil {
			t.Errorf("%+v is accepted: %s", c, got)
		}
	}
	if got, err := unpackCommand("~/shop", true); err != nil || !strings.Contains(got, `d="$HOME"/shop`) {
		t.Errorf("home: %s %v", got, err)
	}
}
