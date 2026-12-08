package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestResourceCredentialLifetimeSecondsRequests(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		for _, tc := range []struct {
			name       string
			value      types.Int64
			wantCreate string
			wantUpdate string
		}{
			{name: "set", value: types.Int64Value(3600), wantCreate: "3600", wantUpdate: "3600"},
			{name: "unset", value: types.Int64Null(), wantUpdate: "null"},
			{name: "unknown", value: types.Int64Unknown()},
		} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				ctx := context.Background()
				var body map[string]json.RawMessage
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					w.Header().Set("Content-Type", "application/json")
					value := body["credential_lifetime_seconds"]
					if len(value) == 0 {
						value = json.RawMessage("null")
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"id":                          "r1",
						"zone_id":                     "z1",
						"credential_lifetime_seconds": value,
					})
				}))
				defer srv.Close()
				r := &ResourceResource{client: testClientFor(t, srv)}
				var schemaResp resource.SchemaResponse
				r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
				model := ResourceModel{
					ID:                        types.StringValue("r1"),
					ZoneID:                    types.StringValue("z1"),
					Name:                      types.StringValue("Test"),
					Identifier:                types.StringValue("https://example.com"),
					CredentialProviderID:      types.StringValue("p1"),
					CredentialLifetimeSeconds: tc.value,
					Metadata:                  types.ObjectNull(ResourceMetadataModel{}.AttributeTypes()),
					OAuth2:                    types.ObjectNull(ResourceOAuth2Model{}.AttributeTypes()),
				}
				plan := tfsdk.Plan{Schema: schemaResp.Schema}
				if diags := plan.Set(ctx, model); diags.HasError() {
					t.Fatal(diags)
				}
				state := tfsdk.State{Schema: schemaResp.Schema}
				if operation == "create" {
					resp := resource.CreateResponse{State: state}
					r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
					if resp.Diagnostics.HasError() {
						t.Fatal(resp.Diagnostics)
					}
					state = resp.State
				} else {
					resp := resource.UpdateResponse{State: state}
					r.Update(ctx, resource.UpdateRequest{Plan: plan}, &resp)
					if resp.Diagnostics.HasError() {
						t.Fatal(resp.Diagnostics)
					}
					state = resp.State
				}
				want := tc.wantCreate
				if operation == "update" {
					want = tc.wantUpdate
				}
				if got := string(body["credential_lifetime_seconds"]); got != want {
					t.Errorf("request lifetime = %q, want %q", got, want)
				}
				var result ResourceModel
				if diags := state.Get(ctx, &result); diags.HasError() {
					t.Fatal(diags)
				}
				expected := tc.value
				if expected.IsUnknown() {
					expected = types.Int64Null()
				}
				if !result.CredentialLifetimeSeconds.Equal(expected) {
					t.Errorf("state lifetime = %s, want %s", result.CredentialLifetimeSeconds, expected)
				}
			})
		}
	}
}

func TestResourceJWTTypRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create bool
		value  types.String
		prior  types.String
		want   string
	}{
		{name: "create default", create: true},
		{name: "create JWT", create: true, value: types.StringValue("JWT"), want: `"JWT"`},
		{name: "update at+jwt", value: types.StringValue("at+jwt"), prior: types.StringValue("JWT"), want: `"at+jwt"`},
		{name: "clear override", prior: types.StringValue("JWT"), want: "null"},
		{name: "omit unconfigured on update"},
		{name: "omit unknown on update", value: types.StringUnknown()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			request := make(chan map[string]json.RawMessage, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				request <- body
				w.Header().Set("Content-Type", "application/json")
				response := map[string]any{"id": "r1", "zone_id": "z1"}
				if value, ok := body["jwt_typ"]; ok {
					response["jwt_typ"] = value
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer srv.Close()

			r := &ResourceResource{client: testClientFor(t, srv)}
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			model := ResourceModel{
				ID:                   types.StringValue("r1"),
				ZoneID:               types.StringValue("z1"),
				Name:                 types.StringValue("Test"),
				Identifier:           types.StringValue("https://example.com"),
				CredentialProviderID: types.StringValue("p1"),
				JWTTyp:               tc.value,
				Metadata:             types.ObjectNull(ResourceMetadataModel{}.AttributeTypes()),
				OAuth2:               types.ObjectNull(ResourceOAuth2Model{}.AttributeTypes()),
			}
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			if diags := plan.Set(ctx, model); diags.HasError() {
				t.Fatal(diags)
			}
			state := tfsdk.State{Schema: schemaResp.Schema}
			if tc.create {
				resp := resource.CreateResponse{State: state}
				r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
				if resp.Diagnostics.HasError() {
					t.Fatal(resp.Diagnostics)
				}
				state = resp.State
			} else {
				model.JWTTyp = tc.prior
				if diags := state.Set(ctx, model); diags.HasError() {
					t.Fatal(diags)
				}
				resp := resource.UpdateResponse{State: state}
				r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
				if resp.Diagnostics.HasError() {
					t.Fatal(resp.Diagnostics)
				}
				state = resp.State
			}
			if got := string((<-request)["jwt_typ"]); got != tc.want {
				t.Errorf("request jwt_typ = %q, want %q", got, tc.want)
			}
			var result ResourceModel
			if diags := state.Get(ctx, &result); diags.HasError() {
				t.Fatal(diags)
			}
			expected := tc.value
			if expected.IsUnknown() {
				expected = types.StringNull()
			}
			if !result.JWTTyp.Equal(expected) {
				t.Errorf("state jwt_typ = %s, want %s", result.JWTTyp, expected)
			}
		})
	}
}
