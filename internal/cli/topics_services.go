package cli

import (
	"context"
	"flag"
	"fmt"

	hiok "github.com/HIOK-Official/hiok-sdk/go"
)

// ── Document databases ─────────────────────────────────────────────────────────────────

func mongoTopic() Topic {
	var name, region, sku, database string
	var storageGb int
	var assumeYes bool
	return Topic{
		Name:    "mongo",
		Summary: "Document databases, for MongoDB drivers",
		Commands: []Command{
			{
				Name: "list", Summary: "List clusters",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					clusters, err := app.Client.MongoClusters(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(clusters, "clusterName", "id", "status", "region", "engineVersion")
				},
			},
			{
				Name: "create", Summary: "Create a cluster",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "cluster name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&sku, "sku", "small", "dev, small, medium or large")
					fs.IntVar(&storageGb, "storage", 20, "storage in GB")
					fs.StringVar(&database, "database", "", "default database")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					where := app.Region(region)
					result, err := app.Client.CreateMongoCluster(ctx, hiok.CreateMongoClusterRequest{
						ClusterName: name, Regions: []string{where}, Region: where, Consistency: "strong",
						Sku: sku, StorageGb: storageGb, DatabaseName: database,
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result, "clusterName", "id", "status", "statusMessage")
				},
			},
			{
				Name: "delete", Summary: "Delete a cluster",
				Flags: func(fs *flag.FlagSet) {
					fs.BoolVar(&assumeYes, "yes", false, "skip the confirmation prompt")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok mongo delete <cluster>")
					}
					if !confirm(fmt.Sprintf("Delete cluster %s? Every document in it is destroyed.", args[0]), assumeYes) {
						app.Print.Message("Nothing was deleted.")
						return nil
					}
					id, err := idOf(app, ctx, "/api/Mongo", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					if err := app.Client.DeleteMongoCluster(ctx, id); err != nil {
						return err
					}
					app.Print.Message("Cluster deleted.")
					return nil
				},
			},
			{
				Name: "connection", Summary: "Show the connection string",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok mongo connection <cluster>")
					}
					id, err := idOf(app, ctx, "/api/Mongo", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					conn, err := app.Client.MongoConnection(ctx, id)
					if err != nil {
						return err
					}
					return app.Print.Record(conn, "connectionString", "host", "port", "username", "replicaSetName", "consistencyOptions")
				},
			},
			{
				Name: "run", Summary: "Run a database command",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&database, "database", "", "database to run against")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) < 2 {
						return fmt.Errorf(`usage: hiok mongo run <cluster> '{"find":"orders","limit":10}'`)
					}
					id, err := idOf(app, ctx, "/api/Mongo", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					result, err := app.Client.RunMongoCommand(ctx, id, database, args[1])
					if err != nil {
						return err
					}
					return app.Print.Record(result, "isSuccess", "elapsedMs", "result", "error")
				},
			},
		},
	}
}

// ── YugabyteDB ──────────────────────────────────────────────────────────────

func yugabyteTopic() Topic {
	var name, regions, sku, database string
	var storageGb int
	var assumeYes bool
	return Topic{
		Name:    "yugabyte",
		Summary: "YugabyteDB clusters",
		Commands: []Command{
			{
				Name: "list", Summary: "List clusters",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					clusters, err := app.Client.YugabyteClusters(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(clusters, "clusterName", "id", "status", "replicationFactor", "engineVersion", "ysqlPort")
				},
			},
			{
				Name: "create", Summary: "Create a cluster",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "cluster name")
					fs.StringVar(&regions, "regions", "", "comma-separated regions; one node each")
					fs.StringVar(&sku, "sku", "small", "dev, small, medium or large")
					fs.IntVar(&storageGb, "storage", 20, "storage in GB")
					fs.StringVar(&database, "database", "", "default database")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					list := splitList(regions)
					if len(list) == 0 {
						list = []string{app.Region("")}
					}
					result, err := app.Client.CreateYugabyteCluster(ctx, hiok.CreateYugabyteClusterRequest{
						ClusterName: name, Regions: list, Region: list[0],
						Sku: sku, StorageGb: storageGb, DatabaseName: database,
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result, "clusterName", "id", "status", "statusMessage", "replicationFactor", "host", "ysqlPort")
				},
			},
			{
				Name: "delete", Summary: "Delete a cluster",
				Flags: func(fs *flag.FlagSet) {
					fs.BoolVar(&assumeYes, "yes", false, "skip the confirmation prompt")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok yugabyte delete <cluster>")
					}
					if !confirm(fmt.Sprintf("Delete cluster %s? Its data is destroyed.", args[0]), assumeYes) {
						app.Print.Message("Nothing was deleted.")
						return nil
					}
					id, err := idOf(app, ctx, "/api/Yugabyte", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					if err := app.Client.DeleteYugabyteCluster(ctx, id); err != nil {
						return err
					}
					app.Print.Message("Cluster deleted.")
					return nil
				},
			},
			{
				Name: "query", Summary: "Run SQL",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) < 2 {
						return fmt.Errorf(`usage: hiok yugabyte query <cluster> "select 1"`)
					}
					id, err := idOf(app, ctx, "/api/Yugabyte", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					result, err := app.Client.YugabyteQuery(ctx, id, args[1], 1000)
					if err != nil {
						return err
					}
					return app.Print.Record(result, "isSuccess", "rowCount", "affected", "elapsedMs", "error")
				},
			},
			{
				Name: "tables", Summary: "List tables",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok yugabyte tables <cluster>")
					}
					id, err := idOf(app, ctx, "/api/Yugabyte", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					tables, err := app.Client.YugabyteTables(ctx, id)
					if err != nil {
						return err
					}
					return app.Print.Table(tables, "schema", "name", "type")
				},
			},
			{
				Name: "connection", Summary: "Show connection details",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok yugabyte connection <cluster>")
					}
					id, err := idOf(app, ctx, "/api/Yugabyte", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					conn, err := app.Client.YugabyteConnection(ctx, id)
					if err != nil {
						return err
					}
					return app.Print.Record(conn)
				},
			},
		},
	}
}

// ── PostgreSQL ──────────────────────────────────────────────────────────────

func postgresTopic() Topic {
	var name, region, version, sku, database, adminUser string
	var storageGb int
	var assumeYes bool
	return Topic{
		Name:    "postgres",
		Summary: "PostgreSQL servers",
		Commands: []Command{
			{
				Name: "list", Summary: "List servers",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					servers, err := app.Client.PostgresDatabases(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(servers, "serverName", "id", "status", "postgresVersion", "host", "port")
				},
			},
			{
				Name: "create", Summary: "Create a server",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "server name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&version, "version", "16", "PostgreSQL major version")
					fs.StringVar(&sku, "sku", "Burstable_B1ms", "size")
					fs.IntVar(&storageGb, "storage", 32, "storage in GB")
					fs.StringVar(&database, "database", "", "initial database")
					fs.StringVar(&adminUser, "admin", "pgadmin", "administrator username")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					result, err := app.Client.CreatePostgres(ctx, hiok.CreatePostgresRequest{
						ServerName: name, Region: app.Region(region), PostgresVersion: version,
						Sku: sku, StorageGb: storageGb, DatabaseName: database, AdminUsername: adminUser,
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result, "serverName", "id", "status", "host", "port", "adminUsername", "databaseName")
				},
			},
			{
				Name: "delete", Summary: "Delete a server",
				Flags: func(fs *flag.FlagSet) {
					fs.BoolVar(&assumeYes, "yes", false, "skip the confirmation prompt")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok postgres delete <database>")
					}
					if !confirm(fmt.Sprintf("Delete server %s? Its data is destroyed.", args[0]), assumeYes) {
						app.Print.Message("Nothing was deleted.")
						return nil
					}
					id, err := idOf(app, ctx, "/api/PostgresDatabase", "server", args[0], "serverName")
					if err != nil {
						return err
					}
					if err := app.Client.DeletePostgres(ctx, id); err != nil {
						return err
					}
					app.Print.Message("Server deleted.")
					return nil
				},
			},
		},
	}
}

// ── ClickHouse ──────────────────────────────────────────────────────────────

func analyticsTopic() Topic {
	var assumeYes bool
	return Topic{
		Name:    "analytics",
		Summary: "ClickHouse clusters",
		Commands: []Command{
			{
				Name: "list", Summary: "List clusters",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					clusters, err := app.Client.AnalyticsClusters(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(clusters, "clusterName", "id", "status", "region", "httpPort")
				},
			},
			{
				Name: "delete", Summary: "Delete a cluster, by its name or id",
				Flags: func(fs *flag.FlagSet) {
					fs.BoolVar(&assumeYes, "yes", false, "skip the confirmation prompt")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok analytics delete <cluster>")
					}
					id, err := idOf(app, ctx, "/api/Analytics", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					if !confirm(fmt.Sprintf("Delete cluster %s? Its data is destroyed.", args[0]), assumeYes) {
						app.Print.Message("Nothing was deleted.")
						return nil
					}
					if err := app.Client.Do(ctx, "DELETE", "/api/Analytics/"+id, nil, nil, true); err != nil {
						return err
					}
					app.Print.Message("Cluster deleted.")
					return nil
				},
			},
			{
				Name: "query", Summary: "Run SQL against a cluster",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) < 2 {
						return fmt.Errorf(`usage: hiok analytics query <cluster> "select 1"`)
					}
					id, err := idOf(app, ctx, "/api/Analytics", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					result, err := app.Client.AnalyticsQuery(ctx, id, args[1], 1000)
					if err != nil {
						return err
					}
					return app.Print.Record(result)
				},
			},
			{
				Name: "tables", Summary: "List tables",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok analytics tables <cluster>")
					}
					id, err := idOf(app, ctx, "/api/Analytics", "cluster", args[0], "clusterName")
					if err != nil {
						return err
					}
					tables, err := app.Client.AnalyticsTables(ctx, id)
					if err != nil {
						return err
					}
					return app.Print.Table(tables)
				},
			},
		},
	}
}
