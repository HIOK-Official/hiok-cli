package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	hiok "github.com/HIOK-Official/hiok-sdk/go"
)

func topics() []Topic {
	return withDeployCommands(append([]Topic{
		authTopic(),
		apiTopic(),
		vmTopic(),
		vnetTopic(),
		containerAppTopic(),
		keyVaultTopic(),
		certificateTopic(),
		mongoTopic(),
		yugabyteTopic(),
		postgresTopic(),
		analyticsTopic(),
		vpnTopic(),
		privateDnsTopic(),
		iotTopic(),
		dpsTopic(),
		publicIPTopic(),
		dockerTopic(),
		swarmTopic(),
		kubernetesTopic(),
		registryTopic(),
		cacheTopic(),
		streamingTopic(),
		costTopic(),
		storageTopic(),
		relationalTopic("mysql", "MySQL servers", "/api/MySqlDatabase"),
		serviceBusTopic(),
		streamJobTopic(),
	}, moreTopics()...))
}

// ── auth ────────────────────────────────────────────────────────────────────

func authTopic() Topic {
	var email, password, endpoint, region, clientID, clientSecret string
	return Topic{
		Name:    "login",
		Summary: "Sign in and store a token",
		Commands: []Command{
			{
				Name:    "run",
				Summary: "Sign in with an email and password",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&email, "email", "", "account email")
					fs.StringVar(&password, "password", "", "account password (or set HIOK_PASSWORD)")
					fs.StringVar(&endpoint, "endpoint", "", "API endpoint, e.g. https://hiokcloud.com")
					fs.StringVar(&region, "region", "", "default region for commands that need one")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if endpoint != "" {
						app.Config.Endpoint = endpoint
						app.Client = hiok.New(endpoint, "")
					}
					if password == "" {
						password = os.Getenv("HIOK_PASSWORD")
					}
					if email == "" || password == "" {
						return fmt.Errorf("--email and --password are required (password may come from HIOK_PASSWORD)")
					}

					if err := app.Client.Login(ctx, email, password); err != nil {
						return err
					}

					app.Config.Email = email
					app.Config.Token = app.Client.Token
					if region != "" {
						app.Config.Region = region
					}
					if err := SaveConfig(app.Config); err != nil {
						return fmt.Errorf("signed in, but the token could not be saved: %w", err)
					}
					app.Print.Message("Signed in as %s. Token saved to %s.", email, ConfigPath())
					return nil
				},
			},
			{
				Name:    "sp",
				Summary: "Sign in as a service principal (client ID and secret) — for CI/CD",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&clientID, "client-id", "", "service principal client ID (or HIOK_CLIENT_ID)")
					fs.StringVar(&clientSecret, "client-secret", "", "client secret (or HIOK_CLIENT_SECRET)")
					fs.StringVar(&endpoint, "endpoint", "", "API endpoint, e.g. https://hiokcloud.com")
					fs.StringVar(&region, "region", "", "default region for commands that need one")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if endpoint != "" {
						app.Config.Endpoint = endpoint
						app.Client = hiok.New(endpoint, "")
					}
					if clientID == "" {
						clientID = os.Getenv("HIOK_CLIENT_ID")
					}
					if clientSecret == "" {
						clientSecret = os.Getenv("HIOK_CLIENT_SECRET")
					}
					if clientID == "" || clientSecret == "" {
						return fmt.Errorf("--client-id and --client-secret are required (or HIOK_CLIENT_ID / HIOK_CLIENT_SECRET)")
					}
					if err := app.Client.LoginServicePrincipal(ctx, clientID, clientSecret); err != nil {
						return err
					}
					// The token lasts an hour. Pipelines should prefer the environment
					// variables, which renew it; the stored token suits a short job.
					app.Config.Email = "service principal " + clientID
					app.Config.Token = app.Client.Token
					if region != "" {
						app.Config.Region = region
					}
					if err := SaveConfig(app.Config); err != nil {
						return fmt.Errorf("signed in, but the token could not be saved: %w", err)
					}
					app.Print.Message("Signed in as service principal %s (token valid for one hour). Saved to %s.", clientID, ConfigPath())
					return nil
				},
			},
			{
				Name:    "status",
				Summary: "Show the endpoint and account currently configured",
				Run: func(ctx context.Context, app *App, args []string) error {
					return app.Print.Record(map[string]any{
						"endpoint":   app.Config.Endpoint,
						"email":      app.Config.Email,
						"region":     app.Region(""),
						"signedIn":   app.Config.Token != "",
						"configFile": ConfigPath(),
					}, "endpoint", "email", "region", "signedIn", "configFile")
				},
			},
			{
				Name:    "logout",
				Summary: "Forget the stored token",
				Run: func(ctx context.Context, app *App, args []string) error {
					app.Config.Token = ""
					if err := SaveConfig(app.Config); err != nil {
						return err
					}
					app.Print.Message("Token removed from %s.", ConfigPath())
					return nil
				},
			},
		},
	}
}

// ── virtual machines ────────────────────────────────────────────────────────

func vmTopic() Topic {
	var vmNetwork, vmPassword string
	var vmPublic bool
	var name, region, image string
	var vcpus int
	var ramGb float64
	return Topic{
		Name:    "vm",
		Summary: "Virtual machines",
		Commands: []Command{
			{
				Name: "list", Summary: "List virtual machines",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					vms, err := app.Client.VirtualMachines(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(vms, "name", "state", "vcpus", "memory", "ipAddress")
				},
			},
			{
				Name: "create", Summary: "Create a virtual machine",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "machine name")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&image, "image", "ubuntu-24.04", "base image")
					fs.IntVar(&vcpus, "vcpus", 1, "virtual CPUs")
					fs.Float64Var(&ramGb, "ram", 1, "memory in GB")
					fs.StringVar(&vmNetwork, "vnet", "", "virtual network (default: \"default\", created if missing)")
					fs.BoolVar(&vmPublic, "public", true, "reachable from the internet (IPv6, and SSH over IPv4 through the region host)")
					fs.StringVar(&vmPassword, "password", "", "sign in with this password instead of a generated SSH key")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					// A VM needs a network. Without --vnet use "default", and make it when
					// this account has none yet — the first VM should not need a second step.
					network := vmNetwork
					if network == "" {
						network = "default"
						nets, err := app.Client.VirtualNetworks(ctx)
						if err != nil {
							return err
						}
						found := false
						for _, n := range nets {
							if strings.EqualFold(str(n, "name", "vnetName"), network) {
								found = true
							}
						}
						if !found {
							app.Print.Message("Creating virtual network %q (10.30.0.0/16)…", network)
							if _, err := app.Client.CreateVirtualNetwork(ctx, hiok.CreateVirtualNetworkRequest{
								Name: network, AddressSpace: "10.30.0.0/16", Region: app.Region(region),
							}); err != nil {
								return fmt.Errorf("creating the default network: %w", err)
							}
						}
					}
					if img := image; img == "ubuntu-24.04" {
						image = "ubuntu-24.04-amd64"
					}
					body := map[string]any{
						"vmName": name, "regions": []string{app.Region(region)}, "sourceFilePath": image,
						"vcpuCount": vcpus, "ramSize": ramGb, "networkName": network,
						// A key the platform keeps, so `hiok vm ssh` works without anyone copying one.
						"authType": "ssh", "generateSshKey": true, "username": "hiok",
					}
					if vmPassword != "" {
						body["authType"], body["generateSshKey"], body["password"] = "password", false, vmPassword
					}
					if err := app.Client.Do(ctx, "POST", "/api/VirtualMachine/create-vm", body, nil, true); err != nil {
						return err
					}
					if vmPublic {
						vms, err := app.Client.VirtualMachines(ctx)
						if err == nil {
							for _, v := range vms {
								if strings.EqualFold(str(v, "name", "vmName"), name) && str(v, "id") != "" {
									if _, err := post(app, ctx, "PUT", "/api/network-access/virtualmachine/"+str(v, "id"), map[string]any{"accessMode": "public"}); err != nil {
										app.Print.Message("Created, but could not make it public: %v", err)
									}
								}
							}
						}
					}
					app.Print.Message("Machine %q requested in %s.", name, app.Region(region))
					return nil
				},
			},
		},
	}
}

// ── virtual networks ────────────────────────────────────────────────────────

func vnetTopic() Topic {
	var name, addressSpace, region, forwardMode string
	return Topic{
		Name:    "vnet",
		Summary: "Virtual networks",
		Commands: []Command{
			{
				Name: "list", Summary: "List virtual networks",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					nets, err := app.Client.VirtualNetworks(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(nets, "name", "id", "region", "status")
				},
			},
			{
				Name: "create", Summary: "Create a virtual network",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "network name")
					fs.StringVar(&addressSpace, "address-space", "10.20.0.0/16", "CIDR for the network")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&forwardMode, "forward-mode", "nat", "nat or route")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					result, err := app.Client.CreateVirtualNetwork(ctx, hiok.CreateVirtualNetworkRequest{
						Name: name, AddressSpace: addressSpace,
						Region: app.Region(region), ForwardMode: forwardMode,
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result)
				},
			},
		},
	}
}

// ── container apps ──────────────────────────────────────────────────────────

func containerAppTopic() Topic {
	var name, image, region, environmentID string
	var targetPort int
	var vcpu, ramGb float64
	var external bool
	var envVars stringSlice
	return Topic{
		Name:    "app",
		Summary: "Container apps and their environments",
		Commands: []Command{
			{
				Name: "list", Summary: "List container apps",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					apps, err := app.Client.ContainerApps(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(apps, "name", "image", "status", "hostPort", "externalIngress", "defaultHostname")
				},
			},
			{
				Name: "create", Summary: "Create a container app",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "app name")
					fs.StringVar(&image, "image", "", "container image")
					fs.StringVar(&region, "region", "", "region")
					fs.StringVar(&environmentID, "environment", "", "environment id to join (name or id)")
					fs.IntVar(&targetPort, "port", 80, "port the app listens on")
					fs.Float64Var(&vcpu, "vcpu", 0.5, "virtual CPUs")
					fs.Float64Var(&ramGb, "ram", 1, "memory in GB")
					fs.BoolVar(&external, "external", true, "publish a host port; false keeps it inside its environment")
					fs.Var(&envVars, "env", "environment variable KEY=VALUE (repeatable)")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" || image == "" {
						return fmt.Errorf("--name and --image are required")
					}
					if environmentID != "" && !isGUID(environmentID) {
						envs, err := app.Client.ContainerAppEnvironments(ctx)
						if err != nil {
							return err
						}
						for _, e := range envs {
							if strings.EqualFold(str(e, "name"), environmentID) {
								environmentID = str(e, "id")
								break
							}
						}
						if !isGUID(environmentID) {
							return fmt.Errorf("no container app environment named %q", environmentID)
						}
					}
					result, err := app.Client.CreateContainerApp(ctx, hiok.CreateContainerAppRequest{
						Name: name, Image: image, Region: app.Region(region),
						EnvironmentID: environmentID, TargetPort: targetPort,
						VCpu: vcpu, RamGb: ramGb, ExternalIngress: external,
						Environment: splitKeyValues(envVars),
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result)
				},
			},
			{
				Name: "delete", Summary: "Delete a container app, by its name or id",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if len(args) == 0 {
						return fmt.Errorf("usage: hiok app delete <app>")
					}
					id, err := idOf(app, ctx, "/api/ContainerApp", "app", args[0], "name")
					if err != nil {
						return err
					}
					if err := app.Client.DeleteContainerApp(ctx, id); err != nil {
						return err
					}
					app.Print.Message("App deleted.")
					return nil
				},
			},
			{
				Name: "env-list", Summary: "List container app environments",
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					envs, err := app.Client.ContainerAppEnvironments(ctx)
					if err != nil {
						return err
					}
					return app.Print.Table(envs, "name", "id", "region", "status", "networkName")
				},
			},
			{
				Name: "env-create", Summary: "Create a container app environment",
				Flags: func(fs *flag.FlagSet) {
					fs.StringVar(&name, "name", "", "environment name")
					fs.StringVar(&region, "region", "", "region")
				},
				Run: func(ctx context.Context, app *App, args []string) error {
					if err := app.RequireToken(); err != nil {
						return err
					}
					if name == "" {
						return fmt.Errorf("--name is required")
					}
					result, err := app.Client.CreateContainerAppEnvironment(ctx, hiok.CreateContainerAppEnvironmentRequest{
						Name: name, Region: app.Region(region),
					})
					if err != nil {
						return err
					}
					return app.Print.Record(result)
				},
			},
		},
	}
}

// stringSlice collects a repeatable flag.
type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}
