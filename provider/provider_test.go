package provider_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	keycard "github.com/keycardai/terraform-provider-keycard/provider"
)

func TestNew(t *testing.T) {
	const version = "1.2.3"
	var metadata provider.MetadataResponse
	keycard.New(version)().Metadata(t.Context(), provider.MetadataRequest{}, &metadata)
	if metadata.TypeName != "keycard" || metadata.Version != version {
		t.Fatalf("got provider %q at version %q, want keycard at %q", metadata.TypeName, metadata.Version, version)
	}
}
