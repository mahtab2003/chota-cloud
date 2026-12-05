package scp

import (
	"fmt"
	"strings"
)

// ---------- game/app template catalogue (Phase 3) ----------
// Templates are DATA, not code paths: each entry names a container
// image, the container-side ports the app listens on (the platform
// allocates matching host ports), default environment, and the
// minimum + default reservation. Creating a workload from a template
// is only valid for kind "game" and is validated against the minimums.

type Template struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	Image          string            `json:"image"`
	ContainerPorts []int             `json:"container_ports"`
	Env            map[string]string `json:"env"`
	MinCPUPercent  int               `json:"min_cpu_percent"`
	MinRAMMB       int               `json:"min_ram_mb"`
	MinDiskMB      int               `json:"min_disk_mb"`
	DefaultCPU     int               `json:"default_cpu_percent"`
	DefaultRAMMB   int               `json:"default_ram_mb"`
	DefaultDiskMB  int               `json:"default_disk_mb"`
	// Category groups the template in the Altare-style create
	// wizard (games | languages | databases). Derived from the id
	// by gameTemplateCategory when a catalogue row does not set it.
	Category string `json:"category,omitempty"`
}

// gameTemplateCategory derives the wizard category for a game/app
// template from its id: Minecraft templates are games, language
// runtimes are languages, database images are databases; anything
// else is a generic app (languages & apps rail).
func gameTemplateCategory(id string) string {
	switch {
	case strings.HasPrefix(id, "minecraft"):
		return "games"
	case strings.Contains(id, "postgres"), strings.Contains(id, "mysql"),
		strings.Contains(id, "mariadb"), strings.Contains(id, "mongo"),
		strings.Contains(id, "redis"):
		return "databases"
	default:
		return "languages"
	}
}

var templateCatalogue = []Template{
	{
		ID: "minecraft-paper", Name: "Minecraft Java (Paper)",
		Description:    "Paper Minecraft server. Accepts the Minecraft EULA via the template env.",
		Image:          "itzg/minecraft-server:latest",
		ContainerPorts: []int{25565},
		Env:            map[string]string{"EULA": "TRUE", "TYPE": "PAPER"},
		MinCPUPercent:  50, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 2048,
	},
	{
		ID: "minecraft-bedrock", Name: "Minecraft Bedrock",
		Description:    "Bedrock dedicated server for console/mobile clients.",
		Image:          "itzg/minecraft-bedrock-server:latest",
		ContainerPorts: []int{19132},
		Env:            map[string]string{"EULA": "TRUE"},
		MinCPUPercent:  25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 2048,
	},
	{
		ID: "node-app", Name: "Node.js app",
		Description:    "Generic Node.js 22 app image; mount or bake your app on port 3000.",
		Image:          "node:22-alpine",
		ContainerPorts: []int{3000},
		Env:            map[string]string{"NODE_ENV": "production"},
		MinCPUPercent:  25, MinRAMMB: 256, MinDiskMB: 1024,
		DefaultCPU: 25, DefaultRAMMB: 256, DefaultDiskMB: 1024,
	},
	{
		ID: "python-app", Name: "Python app",
		Description:    "Generic Python 3.12 app image; serves on port 8000.",
		Image:          "python:3.12-slim",
		ContainerPorts: []int{8000},
		Env:            map[string]string{"PYTHONUNBUFFERED": "1"},
		MinCPUPercent:  25, MinRAMMB: 256, MinDiskMB: 1024,
		DefaultCPU: 25, DefaultRAMMB: 256, DefaultDiskMB: 1024,
	},
}

// Templates returns the catalogue (a copy; callers cannot mutate it).
func Templates() []Template {
	out := make([]Template, len(templateCatalogue))
	copy(out, templateCatalogue)
	for i := range out {
		if out[i].Category == "" {
			out[i].Category = gameTemplateCategory(out[i].ID)
		}
	}
	return out
}

// TemplateByID looks a template up; ok=false for unknown ids.
func TemplateByID(id string) (Template, bool) {
	for _, t := range templateCatalogue {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// validateSizes checks a requested reservation against the template
// minimums (sizes already defaulted by the caller).
func (t Template) validateSizes(cpu, ram, disk int) error {
	if cpu < t.MinCPUPercent || ram < t.MinRAMMB || disk < t.MinDiskMB {
		return fmt.Errorf("%w: template %s requires at least cpu=%d%% ram=%dMB disk=%dMB",
			ErrValidation, t.ID, t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB)
	}
	return nil
}
