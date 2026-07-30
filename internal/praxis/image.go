package praxis

import "github.com/tkan145/praxis-operator/pkg/helper"

const defaultImageVersion = "ghcr.io/praxis-proxy/praxis:latest"

func GetDefaultImageVersion() string {
	return helper.GetEnvVar("RELATED_IMAGE_PRAXIS", defaultImageVersion)
}
