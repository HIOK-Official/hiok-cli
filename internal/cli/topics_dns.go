package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
)

// ── Private DNS zones ───────────────────────────────────────────────────────
//
//   hiok dns zones                                   list zones
//   hiok dns zone-create --name corp.internal
//   hiok dns zone-delete <zone>
//   hiok dns records <zone>
//   hiok dns record-add <zone> --name app --type A --value 10.0.0.4 [--ttl 300]
//   hiok dns record-delete <zone> <record-id>
//   hiok dns links <zone>
//   hiok dns link-add <zone> --vnet-id <id> [--auto-registration]
//   hiok dns link-delete <zone> <link-id>
//
// <zone> is the zone's id or its name.

const dnsZones = "/api/privatedns/zones"

func dnsZoneID(ctx context.Context, app *App, ref string) (string, error) {
	return idOf(app, ctx, dnsZones, "private DNS zone", ref)
}

// dnsSend posts or deletes and returns the answer's data object.
func dnsSend(ctx context.Context, app *App, method, path string, body any) (map[string]any, error) {
	if err := app.RequireToken(); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := app.Client.Do(ctx, method, path, body, &raw, true); err != nil {
		return nil, err
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Data, nil
}

func privateDnsTopic() Topic {
	var name, rtype, value, vnetID string
	var ttl int
	var auto bool
	needZone := func(args []string, usage string) error {
		if len(args) == 0 {
			return fmt.Errorf("usage: hiok dns %s", usage)
		}
		return nil
	}
	return Topic{
		Name:    "dns",
		Summary: "Private DNS zones: records and virtual network links",
		Commands: []Command{
			{
				Name: "zones", Summary: "List private DNS zones",
				Run: func(ctx context.Context, app *App, args []string) error {
					items, err := listItems(app, ctx, dnsZones)
					if err != nil {
						return err
					}
					return app.Print.Table(items, "name", "id", "createdAt")
				},
			},
			{
				Name: "zone-create", Summary: "Create a zone",
				Flags: func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "zone name, e.g. corp.internal") },
				Run: func(ctx context.Context, app *App, args []string) error {
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					zone, err := dnsSend(ctx, app, "POST", dnsZones, map[string]any{"name": name})
					if err != nil {
						return err
					}
					return app.Print.Record(zone, "name", "id", "createdAt")
				},
			},
			{
				Name: "zone-delete", Summary: "Delete a zone, its records and links",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := needZone(args, "zone-delete <zone>"); err != nil {
						return err
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					if _, err := dnsSend(ctx, app, "DELETE", dnsZones+"/"+id, nil); err != nil {
						return err
					}
					app.Print.Message("Zone deleted.")
					return nil
				},
			},
			{
				Name: "records", Summary: "List a zone's records",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := needZone(args, "records <zone>"); err != nil {
						return err
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					items, err := listItems(app, ctx, dnsZones+"/"+id+"/records")
					if err != nil {
						return err
					}
					return app.Print.Table(items, "name", "type", "ttl", "value", "id")
				},
			},
			{
				Name: "record-add", Summary: "Add a record (A, AAAA, CNAME, TXT, MX, SRV)",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "@", `name relative to the zone, or "@" for the zone itself`)
					fs.StringVar(&rtype, "type", "A", "A, AAAA, CNAME, TXT, MX or SRV")
					fs.StringVar(&value, "value", "", `address, host or text; MX "10 mail.corp.internal"; SRV "0 5 443 api.corp.internal"`)
					fs.IntVar(&ttl, "ttl", 300, "seconds, 30-86400")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := needZone(args, "record-add <zone> --name app --type A --value 10.0.0.4"); err != nil {
						return err
					}
					if value == "" {
						return fmt.Errorf("--value is required")
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					rec, err := dnsSend(ctx, app, "POST", dnsZones+"/"+id+"/records",
						map[string]any{"name": name, "type": rtype, "value": value, "ttl": ttl})
					if err != nil {
						return err
					}
					return app.Print.Record(rec, "name", "type", "ttl", "value", "id")
				},
			},
			{
				Name: "record-delete", Summary: "Delete a record",
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) < 2 {
						return fmt.Errorf("usage: hiok dns record-delete <zone> <record-id>")
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					if _, err := dnsSend(ctx, app, "DELETE", dnsZones+"/"+id+"/records/"+args[1], nil); err != nil {
						return err
					}
					app.Print.Message("Record deleted.")
					return nil
				},
			},
			{
				Name: "links", Summary: "List the virtual networks a zone is linked to",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := needZone(args, "links <zone>"); err != nil {
						return err
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					items, err := listItems(app, ctx, dnsZones+"/"+id+"/links")
					if err != nil {
						return err
					}
					return app.Print.Table(items, "name", "vnetId", "autoRegistration", "id")
				},
			},
			{
				Name: "link-add", Summary: "Link a zone to a virtual network",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&vnetID, "vnet-id", "", "virtual network id")
					fs.StringVar(&name, "name", "", "link name (default <network>-link)")
					fs.BoolVar(&auto, "auto-registration", false, "register the network's machines as <machine>.<zone>")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := needZone(args, "link-add <zone> --vnet-id <id> [--auto-registration]"); err != nil {
						return err
					}
					if vnetID == "" {
						return fmt.Errorf("--vnet-id is required")
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					link, err := dnsSend(ctx, app, "POST", dnsZones+"/"+id+"/links",
						map[string]any{"vnetId": vnetID, "name": name, "autoRegistration": auto})
					if err != nil {
						return err
					}
					return app.Print.Record(link, "name", "vnetId", "autoRegistration", "id")
				},
			},
			{
				Name: "link-delete", Summary: "Remove a zone's link to a network",
				Run: func(ctx context.Context, app *App, args []string) error {
					if len(args) < 2 {
						return fmt.Errorf("usage: hiok dns link-delete <zone> <link-id>")
					}
					id, err := dnsZoneID(ctx, app, args[0])
					if err != nil {
						return err
					}
					if _, err := dnsSend(ctx, app, "DELETE", dnsZones+"/"+id+"/links/"+args[1], nil); err != nil {
						return err
					}
					app.Print.Message("Link removed.")
					return nil
				},
			},
		},
	}
}
