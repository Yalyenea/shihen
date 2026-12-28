package collector

import (
	"os"
	"path/filepath"
)

func newKilo() usageSource {
	return newMessageDB("kilo", kiloDBPath)
}

func kiloDBPath(home string) string {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	name := os.Getenv("KILO_DB")
	if filepath.IsAbs(name) {
		return name
	}
	if name == "" {
		name = "kilo.db"
	}
	return filepath.Join(data, "kilo", name)
}
