package runtime

type Catalog struct {
	workloads []Manifest
}

func NewCatalog() Catalog {
	return Catalog{workloads: defaultCatalog()}
}

func (c Catalog) List() []Manifest {
	return append([]Manifest(nil), c.workloads...)
}

func (c Catalog) Get(id string) (Manifest, bool) {
	for _, workload := range c.workloads {
		if workload.ID == id {
			return workload, true
		}
	}
	return Manifest{}, false
}

func (c Catalog) ForHost(host HostKind) []Manifest {
	var workloads []Manifest
	for _, workload := range c.workloads {
		if target, ok := workload.Hosts[host]; ok && target.Enabled {
			workloads = append(workloads, workload)
		}
	}
	return workloads
}

func defaultCatalog() []Manifest {
	return []Manifest{
		{
			ID:           "whatsapp-headless",
			Name:         "WhatsApp Headless",
			Version:      "0.1.0",
			Summary:      "Runs go-whatsapp-web-multidevice with a persisted account session.",
			Category:     "messaging",
			Capabilities: []string{"compose", "headless-browser", "account-session", "persistent-storage", "network-listener"},
			Ports:        []Port{{Name: "REST API", Port: 3003, Protocol: "http"}},
			Secrets: []Secret{{
				Key:         "WHATSAPP_WEBHOOK_SECRET",
				Label:       "Webhook secret",
				Description: "Shared secret used when forwarding WhatsApp events into Xallet services.",
			}},
			Health: &HealthCheck{URL: "http://localhost:3003/healthz"},
			Hosts: map[HostKind]HostTarget{
				HostDesktop: {
					Enabled: true,
					Driver: &Driver{
						Kind:        DriverCompose,
						ComposeFile: "docker-compose.yml",
						Services:    []string{"whatsapp-bot"},
					},
				},
				HostWebExtension: {
					Enabled: false,
					Notes:   "WhatsApp sessions need native browser automation and durable account storage.",
					Driver:  &Driver{Kind: DriverRemoteControl, Reason: "Control this workload through a desktop Xallet host."},
				},
			},
		},
		{
			ID:           "telegram-headless",
			Name:         "Telegram Headless",
			Version:      "0.1.0",
			Summary:      "Runs a local Telegram Bot API/headless client suitable for bots and account automation.",
			Category:     "messaging",
			Capabilities: []string{"compose", "account-session", "persistent-storage", "network-listener"},
			Ports: []Port{
				{Name: "Bot API", Port: 3002, Protocol: "http"},
				{Name: "Stats", Port: 8082, Protocol: "http"},
			},
			Secrets: []Secret{{Key: "TELEGRAM_BOT_TOKEN", Label: "Bot token"}},
			Health:  &HealthCheck{URL: "http://localhost:3002/healthz"},
			Hosts: map[HostKind]HostTarget{
				HostDesktop: {
					Enabled: true,
					Driver: &Driver{
						Kind:        DriverCompose,
						ComposeFile: "docker-compose.yml",
						Services:    []string{"telegram-bot"},
					},
				},
				HostWebExtension: {
					Enabled: false,
					Notes:   "Full Telegram headless clients should run in a desktop or remote runner.",
					Driver:  &Driver{Kind: DriverRemoteControl, Reason: "The extension can supervise but should not own this long-lived native process."},
				},
			},
		},
		{
			ID:           "figurate",
			Name:         "Figurate Service",
			Version:      "0.1.0",
			Summary:      "Hosts the Figurate service as a local workload managed by Xallet.",
			Category:     "application",
			Capabilities: []string{"compose", "webcontainer", "network-listener"},
			Ports:        []Port{{Name: "HTTP", Port: 3220, Protocol: "http"}},
			Health:       &HealthCheck{URL: "http://localhost:3220/healthz"},
			Hosts: map[HostKind]HostTarget{
				HostDesktop: {
					Enabled: true,
					Driver: &Driver{
						Kind:        DriverCompose,
						ComposeFile: "docker-compose.yml",
						Services:    []string{"figurate"},
						Profiles:    []string{"figurate"},
					},
				},
				HostWebExtension: {
					Enabled: true,
					Notes:   "Runs in WebContainer when it only needs browser-supported Node APIs.",
					Driver:  &Driver{Kind: DriverWebContainer, StartCommand: "npm run start", PreviewPort: 3220},
				},
			},
		},
		{
			ID:           "proof-of-presence",
			Name:         "Proof of Presence",
			Version:      "0.1.0",
			Summary:      "The existing location, pin, radar, and collectible stack running as a Xallet workload.",
			Category:     "application",
			Capabilities: []string{"compose", "network-listener", "persistent-storage"},
			Ports: []Port{
				{Name: "Portal API", Port: 8080, Protocol: "http"},
				{Name: "Relay", Port: 4000, Protocol: "ws"},
				{Name: "Frontend", Port: 5173, Protocol: "http"},
			},
			Hosts: map[HostKind]HostTarget{
				HostDesktop: {
					Enabled: true,
					Driver: &Driver{
						Kind:        DriverCompose,
						ComposeFile: "docker-compose.yml",
						Services:    []string{"portal", "relay", "compass", "radar", "frontend", "pgsql", "redis"},
					},
				},
				HostWebExtension: {
					Enabled: false,
					Notes:   "This workload depends on Postgres, Redis, media storage, and native location APIs.",
					Driver:  &Driver{Kind: DriverRemoteControl, Reason: "Control this workload through a desktop or remote Xallet runner."},
				},
			},
		},
	}
}
