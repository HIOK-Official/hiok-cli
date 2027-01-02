package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

// API Management: the steps a release does with it. Publish an API or bring it up to date from its OpenAPI document, point it at the
// new backend, and change the named values that its policies and its backend address hold.

// textOrFile reads a value: as it is, from a file (@name), or from standard input (-), so that a secret need not stand on a command line.
func textOrFile(v string) (string, error) {
	switch {
	case v == "-":
		b, err := io.ReadAll(os.Stdin)
		return strings.TrimRight(string(b), "\r\n"), err
	case strings.HasPrefix(v, "@"):
		b, err := os.ReadFile(v[1:])
		return string(b), err
	}
	return v, nil
}

func apiRecord(app *App, d map[string]any) error {
	setOutput("url", str(d, "url"), false)
	setOutput("api_id", str(d, "id"), false)
	return app.Print.Record(d, "name", "id", "url", "backendUrl", "subscriptionRequired")
}

func apimTopic() Topic {
	var name, backend, file, value, env, product, operation, config, state, which, method, template string
	var open, secret, yes, show, disabled bool
	var limit, cache int
	apiFlags := func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "display name")
		fs.StringVar(&backend, "backend", "", "address of the backend; it may hold a named value, like {{shop-backend}}")
		fs.BoolVar(&open, "open", false, "callers need no subscription key")
	}
	change := func() map[string]any {
		b := map[string]any{}
		if name != "" {
			b["name"] = name
		}
		if backend != "" {
			b["backendUrl"] = backend
		}
		if open {
			b["subscriptionRequired"] = false
		}
		return b
	}
	api := func(ctx context.Context, app *App, ref string) (string, error) {
		return idOf(app, ctx, "/api/apim/apis", "API", ref, "path", "name")
	}
	sure := func(app *App, what string) bool {
		if confirm(what, yes) {
			return true
		}
		app.Print.Message("Nothing was deleted.")
		return false
	}
	yesFlag := func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "skip the confirmation prompt") }

	return Topic{
		Name:    "apim",
		Summary: "API Management: APIs, named values, products, keys and policies",
		Commands: []Command{
			{
				Name: "list", Summary: "List the APIs with the address people call",
				Run: func(ctx context.Context, app *App, args []string) error {
					rows, err := listItems(app, ctx, "/api/apim/apis")
					if err != nil {
						return err
					}
					return app.Print.Table(rows, "name", "path", "url", "backendUrl", "subscriptionRequired")
				},
			},
			{
				Name: "create", Summary: "Publish an API: hiok apim create <path> --backend URL [--name NAME] [--open]", Flags: apiFlags,
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 || backend == "" {
						return fmt.Errorf("usage: hiok apim create <path> --backend URL [--name NAME] [--open]")
					}
					b := change()
					b["path"], b["name"] = args[0], firstNonEmpty(name, args[0])
					resp, err := post(app, ctx, "POST", "/api/apim/apis", b)
					if err != nil {
						return err
					}
					return apiRecord(app, dataOf(resp))
				},
			},
			{
				Name: "update", Summary: "Change an API: its backend, its name, whether it needs a key",
				Flags: func(fs *flag.FlagSet) {
					apiFlags(fs)
					fs.StringVar(&state, "keys", "", "required or open")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim update <api> [--backend URL] [--name NAME] [--keys required|open]")
					}
					b := change()
					switch state {
					case "":
					case "required", "open":
						b["subscriptionRequired"] = state == "required"
					default:
						return fmt.Errorf("--keys is required or open")
					}
					if len(b) == 0 {
						return fmt.Errorf("say what changes: --backend, --name or --keys")
					}
					id, err := api(ctx, app, args[0])
					if err != nil {
						return err
					}
					resp, err := post(app, ctx, "PUT", "/api/apim/apis/"+id, b)
					if err != nil {
						return err
					}
					return apiRecord(app, dataOf(resp))
				},
			},
			{
				Name: "import", Summary: "Publish an API from its OpenAPI document, or bring it up to date: hiok apim import <path> --file openapi.yaml",
				Flags: func(fs *flag.FlagSet) {
					apiFlags(fs)
					fs.StringVar(&file, "file", "", "OpenAPI document, JSON or YAML (- for standard input)")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 || file == "" {
						return fmt.Errorf("usage: hiok apim import <path> --file openapi.yaml [--backend URL]")
					}
					ref := file
					if ref != "-" {
						ref = "@" + strings.TrimPrefix(file, "@")
					}
					text, err := textOrFile(ref)
					if err != nil {
						return err
					}
					b := change()
					b["path"], b["document"] = args[0], text
					resp, err := post(app, ctx, "POST", "/api/apim/apis/import", b)
					if err != nil {
						return err
					}
					d := dataOf(resp)
					app.Print.Message("%s", str(resp, "message"))
					one, _ := d["api"].(map[string]any)
					return apiRecord(app, one)
				},
			},
			{
				Name: "delete", Summary: "Delete an API with its operations and policies", Flags: yesFlag,
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim delete <api> [--yes]")
					}
					id, err := api(ctx, app, args[0])
					if err != nil || !sure(app, "Delete the API "+args[0]+"? Calls to it fail from that moment.") {
						return err
					}
					_, err = post(app, ctx, "DELETE", "/api/apim/apis/"+id, nil)
					return done(app, err, "API deleted.")
				},
			},
			{
				Name: "operations", Summary: "List the operations of an API",
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim operations <api>")
					}
					id, err := api(ctx, app, args[0])
					if err != nil {
						return err
					}
					rows, err := listItems(app, ctx, "/api/apim/apis/"+id+"/operations")
					if err != nil {
						return err
					}
					return app.Print.Table(rows, "method", "urlTemplate", "name", "rateLimitPerMin", "cacheSeconds")
				},
			},
			{
				Name: "operation-set", Summary: "Add an operation, or change its limit and cache: hiok apim operation-set <api> --method GET --template /orders/{id}",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&method, "method", "GET", "method")
					fs.StringVar(&template, "template", "", "path of the operation, like /orders/{id}")
					fs.StringVar(&name, "name", "", "display name")
					fs.IntVar(&limit, "limit", 0, "calls per minute (0: the subscription's)")
					fs.IntVar(&cache, "cache", 0, "keep an answer for so many seconds")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 || template == "" {
						return fmt.Errorf("usage: hiok apim operation-set <api> --method GET --template /orders/{id} [--limit N] [--cache SECONDS]")
					}
					id, err := api(ctx, app, args[0])
					if err != nil {
						return err
					}
					b := map[string]any{"method": strings.ToUpper(method), "urlTemplate": template, "name": name, "cacheSeconds": cache}
					if limit > 0 {
						b["rateLimitPerMin"] = limit
					}
					op, err := findOp(ctx, app, id, method+" "+template)
					if err != nil {
						return err
					}
					if op == nil {
						_, err = post(app, ctx, "POST", "/api/apim/apis/"+id+"/operations", b)
					} else {
						b["description"] = op["description"]
						_, err = post(app, ctx, "PUT", "/api/apim/operations/"+str(op, "id"), b)
					}
					return done(app, err, "Operation saved.")
				},
			},
			{
				Name: "policies", Summary: "List the policies of an API",
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim policies <api>")
					}
					id, err := api(ctx, app, args[0])
					if err != nil {
						return err
					}
					rows, err := listItems(app, ctx, "/api/apim/apis/"+id+"/policies")
					if err != nil {
						return err
					}
					return app.Print.Table(rows, "kind", "config", "enabled", "operationId", "id")
				},
			},
			{
				Name: "policy-set", Summary: "Add a policy, or change the one of this kind: hiok apim policy-set <api> <kind> --config JSON|@file",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&config, "config", "", "configuration as JSON, @file.json or -")
					fs.StringVar(&operation, "operation", "", "only for this operation, like \"GET /orders\" (default: the whole API)")
					fs.BoolVar(&disabled, "disabled", false, "save it turned off")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 2 || config == "" {
						return fmt.Errorf("usage: hiok apim policy-set <api> header|cors|rewrite|ip-filter|response --config JSON|@file [--operation \"GET /orders\"]")
					}
					text, err := textOrFile(config)
					if err != nil {
						return err
					}
					id, err := api(ctx, app, args[0])
					if err != nil {
						return err
					}
					var opID any
					if operation != "" {
						op, err := findOp(ctx, app, id, operation)
						if err != nil {
							return err
						}
						if op == nil {
							return fmt.Errorf("this API has no operation %q", operation)
						}
						opID = str(op, "id")
					}
					rows, err := listItems(app, ctx, "/api/apim/apis/"+id+"/policies")
					if err != nil {
						return err
					}
					// Headers may stand several times, each with its own name; of the other kinds one counts.
					headerOf := func(t string) string {
						var h struct{ Name, On string }
						_ = json.Unmarshal([]byte(t), &h)
						return strings.ToLower(h.Name + "|" + firstNonEmpty(h.On, "request"))
					}
					for _, p := range rows {
						if str(p, "kind") == args[1] && str(p, "operationId") == str(map[string]any{"v": opID}, "v") && (args[1] != "header" || headerOf(str(p, "config")) == headerOf(text)) {
							_, err = post(app, ctx, "PUT", "/api/apim/policies/"+str(p, "id"), map[string]any{"config": text, "enabled": !disabled})
							return done(app, err, "Policy saved.")
						}
					}
					_, err = post(app, ctx, "POST", "/api/apim/apis/"+id+"/policies", map[string]any{"kind": args[1], "config": text, "operationId": opID, "enabled": !disabled})
					return done(app, err, "Policy added.")
				},
			},
			{
				Name: "values", Summary: "List the named values (secret ones without their value)",
				Run: func(ctx context.Context, app *App, args []string) error {
					rows, err := listItems(app, ctx, "/api/apim/named-values")
					if err != nil {
						return err
					}
					for _, r := range rows {
						used, _ := r["usedBy"].([]any)
						r["used by"] = len(used)
						if str(r, "secret") == "true" {
							r["value"] = "(secret)"
						}
					}
					return app.Print.Table(rows, "name", "value", "secret", "used by", "updatedAt")
				},
			},
			{
				Name: "value-set", Summary: "Create or change a named value: hiok apim value-set <name> --value TEXT|@file|- [--secret]",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&value, "value", "", "the value, @file, or - for standard input")
					fs.StringVar(&env, "from-env", "", "take the value from this environment variable, so that it does not stand on the command line")
					fs.BoolVar(&secret, "secret", false, "keep it encrypted and never show it again")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 || (value == "") == (env == "") {
						return fmt.Errorf("usage: hiok apim value-set <name> --value TEXT|@file|- [--secret], or --from-env VARIABLE")
					}
					text, ok := "", true
					var err error
					if env != "" {
						if text, ok = os.LookupEnv(env); !ok {
							return fmt.Errorf("the environment variable %s is not set", env)
						}
					} else if text, err = textOrFile(value); err != nil {
						return err
					}
					b := map[string]any{"value": text}
					if secret {
						b["secret"] = true
					}
					resp, err := post(app, ctx, "PUT", "/api/apim/named-values/"+url.PathEscape(args[0]), b)
					if err != nil {
						return err
					}
					app.Print.Message("%s: %s", args[0], str(resp, "message"))
					return nil
				},
			},
			{
				Name: "value-delete", Summary: "Delete a named value that nothing uses any more", Flags: yesFlag,
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim value-delete <name> [--yes]")
					}
					if !sure(app, "Delete the named value "+args[0]+"?") {
						return nil
					}
					_, err := post(app, ctx, "DELETE", "/api/apim/named-values/"+url.PathEscape(args[0]), nil)
					return done(app, err, "Named value deleted.")
				},
			},
			{
				Name: "product-set", Summary: "Create a product, or change which APIs are in it: hiok apim product-set <name> --apis shop,stock",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&product, "apis", "", "paths, names or ids of its APIs, with commas")
					fs.StringVar(&state, "state", "", "published or draft")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 {
						return fmt.Errorf("usage: hiok apim product-set <name> [--apis shop,stock] [--state published|draft]")
					}
					b := map[string]any{"name": args[0]}
					if product != "" {
						ids := []string{}
						for _, ref := range splitList(product) {
							id, err := api(ctx, app, ref)
							if err != nil {
								return err
							}
							ids = append(ids, id)
						}
						b["apiIds"] = ids
					}
					if state != "" {
						b["published"] = state == "published"
					}
					rows, err := listItems(app, ctx, "/api/apim/products")
					if err != nil {
						return err
					}
					for _, p := range rows {
						if strings.EqualFold(str(p, "name"), args[0]) || strings.EqualFold(str(p, "id"), args[0]) {
							delete(b, "name")
							_, err = post(app, ctx, "PUT", "/api/apim/products/"+str(p, "id"), b)
							return done(app, err, "Product saved.")
						}
					}
					_, err = post(app, ctx, "POST", "/api/apim/products", b)
					return done(app, err, "Product created.")
				},
			},
			{
				Name: "key", Summary: "The key of a subscription; makes the subscription if there is none: hiok apim key <subscription> --product NAME",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&product, "product", "", "product, for a new subscription")
					fs.IntVar(&limit, "limit", 60, "calls per minute, for a new subscription")
					fs.StringVar(&which, "which", "primary", "primary or secondary")
					fs.BoolVar(&show, "show-key", false, "print the key instead of masking it")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) != 1 || (which != "primary" && which != "secondary") {
						return fmt.Errorf("usage: hiok apim key <subscription> [--product NAME] [--which primary|secondary] [--show-key]")
					}
					rows, err := listItems(app, ctx, "/api/apim/subscriptions")
					if err != nil {
						return err
					}
					var sub map[string]any
					for _, s := range rows {
						if strings.EqualFold(str(s, "name"), args[0]) || strings.EqualFold(str(s, "id"), args[0]) {
							sub = s
						}
					}
					if sub == nil {
						if product == "" {
							return fmt.Errorf("no subscription named %q; add --product to make one", args[0])
						}
						id, err := idOf(app, ctx, "/api/apim/products", "product", product)
						if err != nil {
							return err
						}
						resp, err := post(app, ctx, "POST", "/api/apim/subscriptions", map[string]any{"name": args[0], "productId": id, "rateLimitPerMin": limit})
						if err != nil {
							return err
						}
						sub = dataOf(resp)
					}
					key := str(sub, which+"Key")
					setOutput("key", key, true)
					if !show {
						key = "******** (use --show-key)"
					}
					return app.Print.Record(map[string]any{"name": str(sub, "name"), "state": str(sub, "state"), "rateLimitPerMin": sub["rateLimitPerMin"], "key": key}, "name", "state", "rateLimitPerMin", "key")
				},
			},
		},
	}
}

func done(app *App, err error, text string) error {
	if err == nil {
		app.Print.Message("%s", text)
	}
	return err
}

// findOp is the operation written like "GET /orders/{id}", or nil.
func findOp(ctx context.Context, app *App, apiID, ref string) (map[string]any, error) {
	rows, err := listItems(app, ctx, "/api/apim/apis/"+apiID+"/operations")
	if err != nil {
		return nil, err
	}
	m, t, _ := strings.Cut(strings.TrimSpace(ref), " ")
	t = "/" + strings.Trim(strings.TrimSpace(t), "/")
	for _, o := range rows {
		if strings.EqualFold(str(o, "method"), m) && str(o, "urlTemplate") == t {
			return o, nil
		}
	}
	return nil, nil
}
