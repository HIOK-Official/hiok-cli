package cli

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"strings"
)

// The remaining kinds: storage, the relational engines, messaging, and the jobs
// that read a stream.
//
// Split from topics_platform.go only because one file of every service is hard
// to read, not because these are different in kind.

// ── storage ─────────────────────────────────────────────────────────────────

func storageTopic() Topic {
	var name, id, prefix string
	return Topic{
		Name:    "storage",
		Summary: "Storage accounts and what is in them",
		Commands: []Command{
			{
				Name: "list", Summary: "List storage accounts",
				Run: func(ctx context.Context, app *App, args []string) error {
					return get(app, ctx, "/api/StorageAccount", "name", "status", "storageTier", "usedBytes", "primaryRegion")
				},
			},
			{
				Name: "create", Summary: "Create a storage account",
				Flags: func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "account name") },
				Run: func(ctx context.Context, app *App, args []string) error {
					if name == "" && len(args) > 0 {
						name = args[0]
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					if _, err := post(app, ctx, "POST", "/api/StorageAccount", map[string]any{"name": name}); err != nil {
						return err
					}
					app.Print.Message("Storage account %q created.", name)
					return nil
				},
			},
			{
				Name: "ls", Summary: "List what is in an account",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&id, "id", "", "storage account name or id")
					fs.StringVar(&prefix, "path", "", "folder to list")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if id == "" && len(args) > 0 {
						id = args[0]
					}
					if id == "" {
						return fmt.Errorf("--id is required")
					}
					id, err := idOf(app, ctx, "/api/StorageAccount", "storage account", id)
					if err != nil {
						return err
					}
					path := "/api/StorageAccount/" + id + "/items"
					if prefix != "" {
						path += "?path=" + prefix
					}
					return get(app, ctx, path, "name", "mimeType", "sizeDisplay", "updatedAt")
				},
			},
			deleteCommand("storage account", "/api/StorageAccount", "name"),
		},
	}
}

// ── the relational engines ──────────────────────────────────────────────────

// relationalTopic is a managed relational engine: MySQL.
func relationalTopic(topicName, summary, apiPath string) Topic {
	var name, region, sku, database, sql, id string
	var storageGb int

	return Topic{
		Name:    topicName,
		Summary: summary,
		Commands: []Command{
			{
				Name: "list", Summary: "List servers",
				Run: func(ctx context.Context, app *App, args []string) error {
					return get(app, ctx, apiPath, "serverName", "status", "sku", "region")
				},
			},
			{
				Name: "create", Summary: "Create a server",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "server name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&sku, "sku", "Burstable_B1ms", "size")
					fs.StringVar(&database, "database", "", "a database to create with it")
					fs.IntVar(&storageGb, "storage", 32, "storage in GiB")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					body := map[string]any{
						"serverName": name, "region": app.Region(region),
						"sku": sku, "storageGb": storageGb,
					}
					if database != "" {
						body["databaseName"] = database
					}
					resp, err := post(app, ctx, "POST", apiPath, body)
					if err != nil {
						return err
					}
					// The generated password is shown once, on create, and never again.
					if data, ok := resp["data"].(map[string]any); ok {
						if password, ok := data["adminPassword"].(string); ok && password != "" {
							app.Print.Message("Server %q created.\nAdministrator password: %s\nThis is the only time it is shown.", name, password)
							return nil
						}
					}
					app.Print.Message("Server %q created.", name)
					return nil
				},
			},
			{
				Name: "connection", Summary: "How to connect to a server",
				Flags: func(fs *flag.FlagSet) { fs.StringVar(&id, "id", "", "server name or id") },
				Run: func(ctx context.Context, app *App, args []string) error {
					if id == "" && len(args) > 0 {
						id = args[0]
					}
					if id == "" {
						return fmt.Errorf("--id is required")
					}
					if err := app.RequireToken(); err != nil {
						return err
					}
					server, err := idOf(app, ctx, apiPath, "server", id, "serverName")
					if err != nil {
						return err
					}
					var resp map[string]any
					if err := app.Client.Do(ctx, "GET", apiPath+"/"+server+"/connection", nil, &resp, true); err != nil {
						return err
					}
					data, _ := resp["data"].(map[string]any)
					return app.Print.Record(data)
				},
			},
			{
				Name: "query", Summary: "Run a statement",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&id, "id", "", "server name or id")
					fs.StringVar(&sql, "sql", "", "the statement to run")
					fs.StringVar(&database, "database", "", "which database to run it against")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if id == "" && len(args) > 0 {
						id = args[0]
					}
					if id == "" || sql == "" {
						return fmt.Errorf("usage: hiok %s query <server> --sql \"select 1\"", topicName)
					}
					body := map[string]any{"sql": sql}
					if database != "" {
						body["database"] = database
					}
					if err := app.RequireToken(); err != nil {
						return err
					}
					server, err := idOf(app, ctx, apiPath, "server", id, "serverName")
					if err != nil {
						return err
					}
					var resp struct {
						Data struct {
							Rows []map[string]any `json:"rows"`
						} `json:"data"`
					}
					if err := app.Client.Do(ctx, "POST", apiPath+"/"+server+"/query", body, &resp, true); err != nil {
						return err
					}
					return app.Print.Table(resp.Data.Rows)
				},
			},
			deleteCommand("server", apiPath, "serverName"),
		},
	}
}

// ── messaging ───────────────────────────────────────────────────────────────

func serviceBusTopic() Topic {
	var name, region, sku, namespaceID, body, subject, session, subscription string
	var most int
	return Topic{
		Name:    "servicebus",
		Summary: "Messaging namespaces, queues and topics",
		Commands: []Command{
			{
				Name: "list", Summary: "List namespaces",
				Run: func(ctx context.Context, app *App, args []string) error {
					return get(app, ctx, "/api/ServiceBus/namespaces", "name", "sku", "status", "primaryRegion")
				},
			},
			{
				Name: "create", Summary: "Create a namespace",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "namespace name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&sku, "sku", "standard", "basic, standard or premium")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					body := map[string]any{"name": name, "sku": sku, "primaryRegion": app.Region(region)}
					if _, err := post(app, ctx, "POST", "/api/ServiceBus/namespaces", body); err != nil {
						return err
					}
					app.Print.Message("Namespace %q created.", name)
					return nil
				},
			},
			{
				Name: "queues", Summary: "List the queues in a namespace",
				Flags: func(fs *flag.FlagSet) { fs.StringVar(&namespaceID, "namespace", "", "namespace name or id") },
				Run: func(ctx context.Context, app *App, args []string) error {
					if namespaceID == "" && len(args) > 0 {
						namespaceID = args[0]
					}
					if namespaceID == "" {
						return fmt.Errorf("--namespace is required")
					}
					namespaceID, err := idOf(app, ctx, "/api/ServiceBus/namespaces", "namespace", namespaceID)
					if err != nil {
						return err
					}
					return get(app, ctx,
						"/api/ServiceBus/namespaces/"+namespaceID+"/queues",
						"name", "activeMessageCount", "deadLetterMessageCount", "status")
				},
			},
			{
				Name: "create-queue", Summary: "Create a queue",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&namespaceID, "namespace", "", "namespace name or id")
					fs.StringVar(&name, "name", "", "queue name")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if namespaceID == "" || name == "" {
						return fmt.Errorf("--namespace and --name are required")
					}
					namespaceID, err := idOf(app, ctx, "/api/ServiceBus/namespaces", "namespace", namespaceID)
					if err != nil {
						return err
					}
					path := "/api/ServiceBus/namespaces/" + namespaceID + "/queues"
					if _, err := post(app, ctx, "POST", path, map[string]any{"name": name}); err != nil {
						return err
					}
					app.Print.Message("Queue %q created.", name)
					return nil
				},
			},
			{
				Name: "topics", Summary: "List the topics in a namespace",
				Flags: func(fs *flag.FlagSet) { fs.StringVar(&namespaceID, "namespace", "", "namespace name or id") },
				Run: func(ctx context.Context, app *App, args []string) error {
					if namespaceID == "" && len(args) > 0 {
						namespaceID = args[0]
					}
					if namespaceID == "" {
						return fmt.Errorf("--namespace is required")
					}
					namespaceID, err := idOf(app, ctx, "/api/ServiceBus/namespaces", "namespace", namespaceID)
					if err != nil {
						return err
					}
					return get(app, ctx,
						"/api/ServiceBus/namespaces/"+namespaceID+"/topics",
						"name", "subscriptionCount", "status")
				},
			},
			{
				Name: "send", Summary: "Send a message to a queue or topic",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&namespaceID, "namespace", "", "namespace name or id")
					fs.StringVar(&name, "to", "", "queue or topic")
					fs.StringVar(&body, "body", "", "the message")
					fs.StringVar(&subject, "subject", "", "subject")
					fs.StringVar(&session, "session", "", "session id, for queues with sessions")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if namespaceID == "" || name == "" || body == "" {
						return fmt.Errorf("--namespace, --to and --body are required")
					}
					namespaceID, err := idOf(app, ctx, "/api/ServiceBus/namespaces", "namespace", namespaceID)
					if err != nil {
						return err
					}
					message := map[string]any{"body": body}
					if subject != "" {
						message["subject"] = subject
					}
					if session != "" {
						message["sessionId"] = session
					}
					if _, err := post(app, ctx, "POST", "/api/ServiceBus/namespaces/"+namespaceID+"/entities/"+url.PathEscape(name)+"/messages", message); err != nil {
						return err
					}
					app.Print.Message("Sent to %q.", name)
					return nil
				},
			},
			{
				Name: "receive", Summary: "Receive messages from a queue or subscription and complete them",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&namespaceID, "namespace", "", "namespace name or id")
					fs.StringVar(&name, "from", "", "queue or topic")
					fs.StringVar(&subscription, "subscription", "", "subscription, for a topic")
					fs.IntVar(&most, "max", 10, "at most this many")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if namespaceID == "" || name == "" {
						return fmt.Errorf("--namespace and --from are required")
					}
					namespaceID, err := idOf(app, ctx, "/api/ServiceBus/namespaces", "namespace", namespaceID)
					if err != nil {
						return err
					}
					path := "/api/ServiceBus/namespaces/" + namespaceID + "/entities/" + url.PathEscape(name) + "/messages/receive"
					if subscription != "" {
						path += "?subscription=" + url.QueryEscape(subscription)
					}
					answer, err := post(app, ctx, "POST", path, map[string]any{"maxMessages": most, "maxWaitSeconds": 5, "receiveMode": "receive_and_delete"})
					if err != nil {
						return err
					}
					rows := []map[string]any{}
					found, _ := answer["data"].([]any)
					for _, one := range found {
						if message, ok := one.(map[string]any); ok {
							rows = append(rows, message)
						}
					}
					return app.Print.Table(rows, "enqueuedTime", "subject", "body")
				},
			},
			deleteCommand("namespace", "/api/ServiceBus/namespaces", "name"),
		},
	}
}

// ── stream analytics ────────────────────────────────────────────────────────

func streamJobTopic() Topic {
	const jobs = "/api/StreamAnalytics"
	var name, region, size, network string
	var storage int
	// on runs a command that is about one job, named by its name or its id, and has want more words after it.
	on := func(want int, usage string, do func(ctx context.Context, app *App, path, job string, rest []string) error) func(context.Context, *App, []string) error {
		return func(ctx context.Context, app *App, args []string) error {
			if len(args) < 1+want {
				return fmt.Errorf("usage: hiok streamjob %s", usage)
			}
			if err := app.RequireToken(); err != nil {
				return err
			}
			job, err := resolve(app, ctx, jobs, "job", args[0], "jobName")
			if err != nil {
				return err
			}
			return do(ctx, app, jobs+"/"+str(job, "id"), str(job, "jobName"), args[1:])
		}
	}
	// answer prints what the engine said: rows, or why it refused.
	answer := func(app *App, resp map[string]any) error {
		data := dataOf(resp)
		if why := str(data, "error"); why != "" {
			return fmt.Errorf("%s", why)
		}
		columns := []string{}
		names, _ := data["columns"].([]any)
		for _, c := range names {
			columns = append(columns, fmt.Sprint(c))
		}
		rows := []map[string]any{}
		lines, _ := data["rows"].([]any)
		for _, line := range lines {
			cells, _ := line.([]any)
			row := map[string]any{}
			for i, cell := range cells {
				if i < len(columns) {
					row[columns[i]] = cell
				}
			}
			rows = append(rows, row)
		}
		return app.Print.Table(rows, columns...)
	}
	return Topic{
		Name:    "streamjob",
		Summary: "Stream analytics jobs",
		Commands: []Command{
			{
				Name: "list", Summary: "List jobs",
				Run: func(ctx context.Context, app *App, args []string) error {
					return get(app, ctx, jobs, "jobName", "status", "sku", "region")
				},
			},
			{
				Name: "create", Summary: "Create a job",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "job name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&size, "size", "small", "dev, small, medium or large")
					fs.IntVar(&storage, "storage-gb", 20, "room for what the job remembers")
					fs.StringVar(&network, "network", "private", "private, or public for an address on the internet")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					body := map[string]any{"jobName": name, "region": app.Region(region), "sku": size, "storageGb": storage, "networkMode": network}
					if _, err := post(app, ctx, "POST", jobs, body); err != nil {
						return err
					}
					app.Print.Message("Job %q created.", name)
					return nil
				},
			},
			{
				Name: "bindings", Summary: "What a job could read from or write to: bindings eventmesh",
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok streamjob bindings <eventmesh|servicebus|iothub|livestream|postgres|yugabyte|mysql|mongodb|clickhouse>")
					}
					if err := app.RequireToken(); err != nil {
						return err
					}
					var resp map[string]any
					if err := app.Client.Do(ctx, "GET", jobs+"/bindings?connector="+url.QueryEscape(args[0]), nil, &resp, true); err != nil {
						return err
					}
					rows := []map[string]any{}
					found, _ := dataOf(resp)["resources"].([]any)
					for _, r := range found {
						resource, _ := r.(map[string]any)
						paths, _ := resource["paths"].([]any)
						if len(paths) == 0 {
							rows = append(rows, map[string]any{"name": str(resource, "name"), "path": ""})
						}
						for _, one := range paths {
							path, _ := one.(map[string]any)
							rows = append(rows, map[string]any{"name": str(resource, "name"), "path": str(path, "path")})
						}
					}
					return app.Print.Table(rows, "name", "path")
				},
			},
			{
				Name: "inputs", Summary: "What a job reads",
				Run: on(0, "inputs <job>", func(ctx context.Context, app *App, path, _ string, _ []string) error {
					return get(app, ctx, path+"/inputs", "name", "connector", "sourcePath", "startOffset")
				}),
			},
			{
				Name: "outputs", Summary: "Where a job writes",
				Run: on(0, "outputs <job>", func(ctx context.Context, app *App, path, _ string, _ []string) error {
					return get(app, ctx, path+"/outputs", "name", "connector", "sinkPath", "writeMode")
				}),
			},
			{
				Name: "sql", Summary: "Save the query a job runs over its inputs",
				Run: on(1, "sql <job> \"SELECT …\"", func(ctx context.Context, app *App, path, job string, rest []string) error {
					if _, err := post(app, ctx, "PATCH", path, map[string]any{"querySql": strings.Join(rest, " ")}); err != nil {
						return err
					}
					app.Print.Message("Saved. It runs after: hiok streamjob apply %s", job)
					return nil
				}),
			},
			{
				Name: "apply", Summary: "Put inputs, query and outputs into effect",
				Run: on(0, "apply <job>", func(ctx context.Context, app *App, path, job string, _ []string) error {
					resp, err := post(app, ctx, "POST", path+"/transform/apply", nil)
					if err != nil {
						return err
					}
					if why := str(dataOf(resp), "error"); why != "" {
						return fmt.Errorf("%s", why)
					}
					app.Print.Message("Applied to %s.", job)
					return nil
				}),
			},
			{
				Name: "query", Summary: "Ask a job for its results",
				Run: on(1, "query <job> \"SELECT …\"", func(ctx context.Context, app *App, path, _ string, rest []string) error {
					resp, err := post(app, ctx, "POST", path+"/query", map[string]any{"target": "compute", "sql": strings.Join(rest, " "), "limit": 500})
					if err != nil {
						return err
					}
					return answer(app, resp)
				}),
			},
			{
				Name: "status", Summary: "What a job is doing",
				Run: on(0, "status <job>", func(ctx context.Context, app *App, path, _ string, _ []string) error {
					var resp map[string]any
					if err := app.Client.Do(ctx, "GET", path+"/status", nil, &resp, true); err != nil {
						return err
					}
					return app.Print.Record(dataOf(resp))
				}),
			},
			{
				Name: "start", Summary: "Start a job",
				Run: on(0, "start <job>", func(ctx context.Context, app *App, path, job string, _ []string) error {
					if _, err := post(app, ctx, "POST", path+"/start", nil); err != nil {
						return err
					}
					app.Print.Message("Job %s started.", job)
					return nil
				}),
			},
			{
				Name: "stop", Summary: "Stop a job",
				Run: on(0, "stop <job>", func(ctx context.Context, app *App, path, job string, _ []string) error {
					if _, err := post(app, ctx, "POST", path+"/stop", nil); err != nil {
						return err
					}
					app.Print.Message("Job %s stopped.", job)
					return nil
				}),
			},
			{
				Name: "delete", Summary: "Delete a job and what it remembers",
				Run: on(0, "delete <job>", func(ctx context.Context, app *App, path, job string, _ []string) error {
					if err := app.Client.Do(ctx, "DELETE", path, nil, nil, true); err != nil {
						return err
					}
					app.Print.Message("Deleted %s.", job)
					return nil
				}),
			},
		},
	}
}
