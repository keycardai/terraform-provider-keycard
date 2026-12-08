// Package provider exposes the Keycard Terraform provider to the Pulumi bridge.
package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/provider"
	keycard "github.com/keycardai/terraform-provider-keycard/internal/provider"
)

// New returns the provider factory used by the Pulumi bridge.
func New(version string) func() provider.Provider {
	return keycard.New(version)
}
