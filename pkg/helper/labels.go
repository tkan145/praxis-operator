package helper

import (
	"github.com/tkan145/praxis-operator/version"
)

type ComponentType string

const (
	ApplicationType    ComponentType = "application"
	InfrastructureType ComponentType = "infrastructure"
)

func MeteringLabels(componentType ComponentType) map[string]string {
	return map[string]string{
		"com.company":   "Red_Hat",
		"rht.prod_name": "Red_Hat_Integration",
		// It should be updated on release branch
		"rht.prod_ver":  "master",
		"rht.comp":      "rhcl_praxis",
		"rht.comp_ver":  version.PraxisRelease,
		"rht.subcomp":   "praxis",
		"rht.subcomp_t": string(componentType),
	}
}
