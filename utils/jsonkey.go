package utils

import (
	"strings"

	"github.com/samber/lo"
)

func JSONKey(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return lo.SnakeCase(name)
}
