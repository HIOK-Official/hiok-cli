package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"strings"
)

// Resources whose commands are all alike — list, create, delete, by name or id — are
// described here instead of written out one by one.

type option struct {
	flag, json, help string
	kind             string // "" text, "int", "num", "bool", "list" (separated by commas), "json", "region", "sub" (the only subscription, when there is one)
	must             bool
}

type simpleResource struct {
	topic, summary, what string
	path                 string // list and create; delete is path/{id}
	createPath           string // when it is another one
	byName               bool   // delete takes the name, not the id
	columns              []string
	options              []option
}

var simpleResources = []simpleResource{
	{topic: "disk", summary: "Data disks for virtual machines", what: "disk", path: "/api/vm-disks",
		columns: []string{"name", "sizeGb", "vmName", "mountPoint", "regionId"},
		options: []option{{"name", "name", "disk name", "", true}, {"size", "sizeGb", "size in GiB", "int", true}, {"region", "region", "region", "region", false},
			{"vm", "vmName", "attach it to this virtual machine", "", false}, {"prepare", "prepare", "format and mount it in the machine", "bool", false},
			{"mount-point", "mountPoint", "where to mount it, with --prepare", "", false}}},
	{topic: "nic", summary: "Network interfaces", what: "network interface", path: "/api/network-interfaces",
		columns: []string{"name", "virtualNetworkName", "privateIp", "vmName", "regionId"},
		options: []option{{"name", "name", "interface name", "", true}, {"vnet", "virtualNetwork", "virtual network", "", true}, {"region", "region", "region", "region", false},
			{"ip", "privateIp", "a fixed address", "", false}, {"vm", "attachToVm", "plug it into this virtual machine", "", false}}},
	{topic: "nsg", summary: "Network security groups: firewall rules", what: "security group", path: "/api/network-security-groups",
		columns: []string{"name", "regionId", "id"},
		options: []option{{"name", "name", "group name", "", true}, {"region", "region", "region", "region", false}}},
	{topic: "mesh", summary: "Mesh networks: your devices, connected directly", what: "mesh network", path: "/api/mesh",
		columns: []string{"name", "status", "address", "regionId"},
		options: []option{{"name", "name", "network name", "", true}, {"region", "regionId", "region", "region", false}, {"subscription", "subscriptionId", "subscription id", "sub", false},
			{"people", "people", "email addresses that may join, separated by commas", "list", false}, {"description", "description", "description", "", false}}},
	{topic: "ai", summary: "AI Suites", what: "AI Suite", path: "/api/ai/suites",
		columns: []string{"name", "regionId", "role", "id"},
		options: []option{{"name", "name", "suite name", "", true}, {"region", "regionId", "region", "region", false}, {"subscription", "subscriptionId", "subscription id", "sub", false},
			{"description", "description", "description", "", false}}},
	{topic: "marketplace", summary: "What you installed from the Marketplace", what: "deployment", path: "/api/Marketplace/deployments", createPath: "/api/Marketplace/deploy",
		columns: []string{"name", "offerSlug", "status", "endpoint", "regionId"},
		options: []option{{"offer", "offerSlug", "the offer's short name", "", true}, {"plan", "planSlug", "plan", "", false}, {"name", "name", "name of the installation", "", true},
			{"region", "regionId", "region", "region", false}, {"subscription", "subscriptionId", "subscription id", "sub", false},
			{"vnet", "vNetName", "virtual network", "", false}, {"public", "publicAccess", "reachable from the internet", "bool", false},
			{"parameters", "parameters", "answers to the offer's questions, as JSON", "json", false}}},
	{topic: "bridge", summary: "Software switches (OVS)", what: "bridge", path: "/api/OVS/bridges", byName: true,
		columns: []string{"name", "region", "virtualNetwork"},
		options: []option{{"name", "name", "bridge name", "", true}, {"region", "region", "region", "region", false}}},
	{topic: "vxlan", summary: "VXLAN tunnels between a bridge and another host", what: "tunnel", path: "/api/VXLAN/tunnels", byName: true,
		columns: []string{"name", "bridge", "remoteIp", "vni"},
		options: []option{{"name", "name", "tunnel name", "", true}, {"bridge", "bridgeName", "the bridge it is plugged into", "", true}, {"vni", "vni", "network number, the same on both sides", "int", true},
			{"remote-ip", "remoteIP", "the other host", "", true}, {"region", "region", "region", "region", false}, {"port", "destinationPort", "UDP port (default 4790)", "int", false}}},
}

// simpleList reads a list, also where the API wraps it in a name of its own.
func simpleList(ctx context.Context, app *App, r simpleResource) ([]map[string]any, error) {
	if !r.byName {
		return listItems(app, ctx, r.path)
	}
	resp, err := post(app, ctx, "GET", r.path, nil)
	if err != nil {
		return nil, err
	}
	data, _ := resp["data"].(map[string]any)
	for _, key := range []string{"Details", "Tunnels"} {
		if list, ok := data[key].([]any); ok {
			items := []map[string]any{}
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					items = append(items, m)
				}
			}
			return items, nil
		}
	}
	return nil, nil
}

func (r simpleResource) asTopic() Topic {
	var set *flag.FlagSet
	return Topic{Name: r.topic, Summary: r.summary, Commands: []Command{
		{Name: "list", Summary: "List them", Run: func(ctx context.Context, app *App, args []string) error {
			items, err := simpleList(ctx, app, r)
			if err != nil {
				return err
			}
			return app.Print.Table(items, r.columns...)
		}},
		{Name: "create", Summary: "Create one", Flags: func(fs *flag.FlagSet) {
			set = fs
			for _, o := range r.options {
				switch o.kind {
				case "int":
					fs.Int(o.flag, 0, o.help)
				case "num":
					fs.Float64(o.flag, 0, o.help)
				case "bool":
					fs.Bool(o.flag, false, o.help)
				default:
					fs.String(o.flag, "", o.help)
				}
			}
		}, Run: func(ctx context.Context, app *App, args []string) error {
			given := map[string]any{}
			set.Visit(func(f *flag.Flag) { given[f.Name] = f.Value.(flag.Getter).Get() })
			body := map[string]any{}
			for _, o := range r.options {
				v, ok := given[o.flag]
				if !ok && o.must {
					return fmt.Errorf("--%s is required", o.flag)
				}
				text, _ := v.(string)
				switch {
				case o.kind == "region":
					body[o.json] = app.Region(text)
				case o.kind == "sub" && !ok:
					sub, err := onlySubscription(ctx, app)
					if err != nil {
						return err
					}
					body[o.json] = sub
				case !ok:
				case o.kind == "list":
					body[o.json] = splitList(text)
				case o.kind == "json":
					var parsed any
					if err := json.Unmarshal([]byte(text), &parsed); err != nil {
						return fmt.Errorf("--%s is not JSON: %w", o.flag, err)
					}
					body[o.json] = parsed
				default:
					body[o.json] = v
				}
			}
			path := r.path
			if r.createPath != "" {
				path = r.createPath
			}
			if _, err := post(app, ctx, "POST", path, body); err != nil {
				return err
			}
			app.Print.Message("The %s %q was created.", r.what, given["name"])
			return nil
		}},
		{Name: "delete", Summary: "Delete one, by name or id", Run: func(ctx context.Context, app *App, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("usage: hiok %s delete <name>", r.topic)
			}
			ref := args[0]
			if !r.byName {
				id, err := idOf(app, ctx, r.path, r.what, ref)
				if err != nil {
					return err
				}
				ref = id
			}
			if _, err := post(app, ctx, "DELETE", r.path+"/"+url.PathEscape(ref), nil); err != nil {
				return err
			}
			app.Print.Message("The %s %q was deleted.", r.what, args[0])
			return nil
		}},
	}}
}

// onlySubscription is the caller's subscription, when there is no choice to make.
func onlySubscription(ctx context.Context, app *App) (string, error) {
	items, err := listItems(app, ctx, "/api/cloudsubscription")
	if err != nil {
		return "", err
	}
	if len(items) == 1 {
		if sub, ok := items[0]["subscription"].(map[string]any); ok {
			return str(sub, "id"), nil
		}
	}
	return "", fmt.Errorf("say which subscription with --subscription (this account has %d)", len(items))
}

func moreTopics() []Topic {
	out := []Topic{backupTopic()}
	for _, r := range simpleResources {
		out = append(out, r.asTopic())
	}
	return out
}

// backupTopic: the backups of managed databases.
//
//	hiok backup list postgres web-db
//	hiok backup create mysql shop --name before-upgrade
//	hiok backup policy postgres web-db --keep 14 --every 12
//	hiok backup restore postgres <backup-id> --name web-db-2
func backupTopic() Topic {
	var name, region string
	var keep, every int
	paths := map[string]string{"postgres": "/api/PostgresDatabase", "mysql": "/api/MySqlDatabase"}
	server := func(ctx context.Context, app *App, args []string, usage string) (string, string, error) {
		if len(args) < 2 || paths[strings.ToLower(args[0])] == "" {
			return "", "", fmt.Errorf("usage: hiok backup %s", usage)
		}
		base := paths[strings.ToLower(args[0])]
		it, err := resolve(app, ctx, base, "server", args[1], "serverName")
		if err != nil {
			return "", "", err
		}
		return base, base + "/" + str(it, "id") + "/backups", nil
	}
	return Topic{Name: "backup", Summary: "Backups of PostgreSQL and MySQL servers", Commands: []Command{
		{Name: "list", Summary: "List a server's backups: list postgres|mysql <server>", Run: func(ctx context.Context, app *App, args []string) error {
			_, path, err := server(ctx, app, args, "list postgres|mysql <server>")
			if err != nil {
				return err
			}
			resp, err := post(app, ctx, "GET", path, nil)
			if err != nil {
				return err
			}
			items := []map[string]any{}
			list, _ := resp["backups"].([]any)
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					items = append(items, m)
				}
			}
			return app.Print.Table(items, "id", "kind", "state", "name", "createdAt")
		}},
		{Name: "create", Summary: "Back a server up now: create postgres|mysql <server>",
			Flags: func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "a name for the backup") },
			Run: func(ctx context.Context, app *App, args []string) error {
				_, path, err := server(ctx, app, args, "create postgres|mysql <server> [--name ...]")
				if err != nil {
					return err
				}
				if _, err := post(app, ctx, "POST", path, map[string]any{"name": name}); err != nil {
					return err
				}
				app.Print.Message("The backup of %q has started.", args[1])
				return nil
			}},
		{Name: "policy", Summary: "How often and for how long: policy postgres|mysql <server> --keep 14 --every 12",
			Flags: func(fs *flag.FlagSet) {
				fs.IntVar(&keep, "keep", 7, "days a backup is kept, 7 to 35")
				fs.IntVar(&every, "every", 24, "hours between backups: 24, 12 or 6")
			},
			Run: func(ctx context.Context, app *App, args []string) error {
				_, path, err := server(ctx, app, args, "policy postgres|mysql <server> --keep 14 --every 12")
				if err != nil {
					return err
				}
				if _, err := post(app, ctx, "PUT", path+"/policy", map[string]any{"retentionDays": keep, "everyHours": every}); err != nil {
					return err
				}
				app.Print.Message("%q is backed up every %d hours; a backup is kept for %d days.", args[1], every, keep)
				return nil
			}},
		{Name: "restore", Summary: "Make a new server from a backup: restore postgres|mysql <backup-id> --name new-server",
			Flags: func(fs *flag.FlagSet) {
				fs.StringVar(&name, "name", "", "name of the new server")
				fs.StringVar(&region, "region", "", "region")
			},
			Run: func(ctx context.Context, app *App, args []string) error {
				if len(args) < 2 || paths[strings.ToLower(args[0])] == "" || name == "" {
					return fmt.Errorf("usage: hiok backup restore postgres|mysql <backup-id> --name new-server")
				}
				if _, err := post(app, ctx, "POST", paths[strings.ToLower(args[0])], map[string]any{"serverName": name, "region": app.Region(region), "restoreFromBackupId": args[1]}); err != nil {
					return err
				}
				app.Print.Message("%q is being made from the backup. Its users and passwords are those of the backup.", name)
				return nil
			}},
		{Name: "delete", Summary: "Delete a backup: delete postgres|mysql <server> <backup-id>", Run: func(ctx context.Context, app *App, args []string) error {
			_, path, err := server(ctx, app, args, "delete postgres|mysql <server> <backup-id>")
			if err != nil || len(args) < 3 {
				return fmt.Errorf("usage: hiok backup delete postgres|mysql <server> <backup-id>")
			}
			if _, err := post(app, ctx, "DELETE", path+"/"+url.PathEscape(args[2]), nil); err != nil {
				return err
			}
			app.Print.Message("The backup was deleted.")
			return nil
		}},
	}}
}
