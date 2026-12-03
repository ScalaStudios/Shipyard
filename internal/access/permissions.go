package access

import (
	"slices"
	"strings"
)

type Permission string

const (
	ProjectsRead      Permission = "projects:read"
	ProjectsWrite     Permission = "projects:write"
	PipelinesRead     Permission = "pipelines:read"
	PipelinesWrite    Permission = "pipelines:write"
	PipelinesRun      Permission = "pipelines:run"
	LogsRead          Permission = "logs:read"
	DeploymentsRead   Permission = "deployments:read"
	DeploymentsWrite  Permission = "deployments:write"
	EnvironmentsRead  Permission = "environments:read"
	EnvironmentsWrite Permission = "environments:write"
	RegistryRead      Permission = "registry:read"
	RegistryWrite     Permission = "registry:write"
	ReleasesRead      Permission = "releases:read"
	ReleasesWrite     Permission = "releases:write"
	RunnersRead       Permission = "runners:read"
	RunnersWrite      Permission = "runners:write"
	SecretsList       Permission = "secrets:list"
	SecretsWrite      Permission = "secrets:write"
	OrgRead           Permission = "org:read"
	OrgMembersWrite   Permission = "org:members:write"
	OrgIntegrations   Permission = "org:integrations:write"
	WebhooksRead      Permission = "webhooks:read"
	WebhooksWrite     Permission = "webhooks:write"
	AuditRead         Permission = "audit:read"
	ProfileRead       Permission = "profile:read"
	InstanceAdmin     Permission = "instance:admin"
)

type Definition struct {
	ID          Permission   `json:"id"`
	Group       string       `json:"group"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	Implies     []Permission `json:"implies,omitempty"`
	AdminOnly   bool         `json:"admin_only,omitempty"`
	Sensitive   bool         `json:"sensitive,omitempty"`
}

var Registry = []Definition{
	{ID: ProfileRead, Group: "Account", Label: "Read profile", Description: "Read your own profile, avatar and notifications."},
	{ID: OrgRead, Group: "Organization", Label: "Read organization", Description: "Read organization details and members."},
	{ID: OrgMembersWrite, Group: "Organization", Label: "Manage members", Description: "Add, remove and change the role of members.", Implies: []Permission{OrgRead}, Sensitive: true},
	{ID: OrgIntegrations, Group: "Organization", Label: "Manage integrations", Description: "Forge credentials, imports, GitHub App links and Discord.", Implies: []Permission{OrgRead}, Sensitive: true},
	{ID: AuditRead, Group: "Organization", Label: "Read audit log", Description: "Read the organization audit log.", Implies: []Permission{OrgRead}},
	{ID: ProjectsRead, Group: "Projects", Label: "Read projects", Description: "List projects and read their settings.", Implies: []Permission{OrgRead}},
	{ID: ProjectsWrite, Group: "Projects", Label: "Manage projects", Description: "Create projects and manage repository connections.", Implies: []Permission{ProjectsRead}},
	{ID: PipelinesRead, Group: "Pipelines", Label: "Read pipelines and runs", Description: "Read pipeline definitions, runs and jobs.", Implies: []Permission{ProjectsRead}},
	{ID: PipelinesWrite, Group: "Pipelines", Label: "Edit pipelines", Description: "Create and update pipeline definitions.", Implies: []Permission{PipelinesRead}},
	{ID: PipelinesRun, Group: "Pipelines", Label: "Trigger and cancel runs", Description: "Start runs and cancel running ones.", Implies: []Permission{PipelinesRead}},
	{ID: LogsRead, Group: "Pipelines", Label: "Read build logs", Description: "Read job logs. Logs may contain masked secret output.", Implies: []Permission{PipelinesRead}},
	{ID: EnvironmentsRead, Group: "Delivery", Label: "Read environments", Description: "List deployment environments.", Implies: []Permission{ProjectsRead}},
	{ID: EnvironmentsWrite, Group: "Delivery", Label: "Manage environments", Description: "Create deployment environments.", Implies: []Permission{EnvironmentsRead}},
	{ID: DeploymentsRead, Group: "Delivery", Label: "Read deployments", Description: "Read deployment history and status.", Implies: []Permission{EnvironmentsRead}},
	{ID: DeploymentsWrite, Group: "Delivery", Label: "Deploy", Description: "Create deployments to the selected environments.", Implies: []Permission{DeploymentsRead}, Sensitive: true},
	{ID: ReleasesRead, Group: "Delivery", Label: "Read releases", Description: "Read releases and their assets.", Implies: []Permission{ProjectsRead}},
	{ID: ReleasesWrite, Group: "Delivery", Label: "Create releases", Description: "Create releases from artifacts and images.", Implies: []Permission{ReleasesRead}},
	{ID: RegistryRead, Group: "Registry", Label: "Pull packages and images", Description: "Download artifacts, packages and OCI images.", Implies: []Permission{ProjectsRead}},
	{ID: RegistryWrite, Group: "Registry", Label: "Publish packages and images", Description: "Upload artifacts, publish packages and push images.", Implies: []Permission{RegistryRead}},
	{ID: RunnersRead, Group: "Infrastructure", Label: "Read runners", Description: "List runners and their state.", Implies: []Permission{OrgRead}},
	{ID: RunnersWrite, Group: "Infrastructure", Label: "Register runners", Description: "Create runner registration and install tokens.", Implies: []Permission{RunnersRead}, Sensitive: true},
	{ID: SecretsList, Group: "Secrets", Label: "List secret names", Description: "List secret names and metadata. Values are never readable.", Implies: []Permission{OrgRead}},
	{ID: SecretsWrite, Group: "Secrets", Label: "Write secrets", Description: "Create and overwrite secret values. Values stay write-only.", Implies: []Permission{SecretsList}, Sensitive: true},
	{ID: WebhooksRead, Group: "Webhooks", Label: "Read webhook deliveries", Description: "Read incoming repository webhook deliveries.", Implies: []Permission{ProjectsRead}},
	{ID: WebhooksWrite, Group: "Webhooks", Label: "Manage notification webhooks", Description: "Create, test and remove outgoing notification webhooks.", Implies: []Permission{WebhooksRead, OrgRead}},
	{ID: InstanceAdmin, Group: "Instance", Label: "Instance administration", Description: "Instance settings, authentication providers and all users. Only granted to instance admins.", AdminOnly: true, Sensitive: true},
}

var byID = func() map[Permission]Definition {
	out := map[Permission]Definition{}
	for _, d := range Registry {
		out[d.ID] = d
	}
	return out
}()

func Known(p Permission) bool {
	_, ok := byID[p]
	return ok
}

func Lookup(p Permission) (Definition, bool) {
	d, ok := byID[p]
	return d, ok
}

func Expand(perms []string) []Permission {
	seen := map[Permission]bool{}
	var walk func(Permission)
	walk = func(p Permission) {
		if seen[p] || !Known(p) {
			return
		}
		seen[p] = true
		for _, implied := range byID[p].Implies {
			walk(implied)
		}
	}
	for _, raw := range perms {
		walk(Permission(strings.TrimSpace(raw)))
	}
	out := make([]Permission, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func Has(granted []string, required Permission) bool {
	return slices.Contains(Expand(granted), required)
}
