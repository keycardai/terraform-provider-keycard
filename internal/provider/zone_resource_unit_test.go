package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestZoneSessionLifetimes(t *testing.T) {
	const regular = "session_max_lifetime_seconds"
	const background = "background_session_max_lifetime_seconds"
	var mu sync.Mutex
	var description *string
	lifetimes := map[string]int{regular: 86400, background: 7776000}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "POST /service-account-token":
			_, _ = fmt.Fprint(w, `{"access_token":"test-token","token_type":"Bearer"}`)
			return
		case "GET /zones/z1/policy-schemas":
			_, _ = fmt.Fprint(w, `{}`)
			return
		case "DELETE /zones/z1":
			w.Header().Del("Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		case "POST /zones", "PATCH /zones/z1", "GET /zones/z1":
		default:
			http.NotFound(w, req)
			return
		}

		mu.Lock()
		defer mu.Unlock()

		if req.Method != http.MethodGet {
			var body struct {
				Description *string `json:"description"`
				Protocols   struct {
					OAuth2 map[string]json.RawMessage `json:"oauth2"`
				} `json:"protocols"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Method == http.MethodPost {
				for _, field := range []string{regular, background} {
					if body.Protocols.OAuth2[field] != nil {
						t.Errorf("create sent an omitted %s", field)
					}
				}
			}
			description = body.Description
			for _, field := range []string{regular, background} {
				if raw := body.Protocols.OAuth2[field]; raw != nil {
					var seconds int
					if err := json.Unmarshal(raw, &seconds); err != nil || seconds == 0 {
						t.Errorf("invalid %s: %s", field, raw)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					lifetimes[field] = seconds
				}
			}
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"id":          "z1",
			"name":        "Lifetime test",
			"description": description,
			"protocols": map[string]any{"oauth2": map[string]any{
				"pkce_required": true,
				"dcr_enabled":   true,
				regular:         lifetimes[regular],
				background:      lifetimes[background],
			}},
		}); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	config := func(oauth2, description string) string {
		return fmt.Sprintf(`
provider "keycard" {
  endpoint      = %q
  client_id     = "test-client"
  client_secret = "test-secret"
}

resource "keycard_zone" "test" {
  name        = "Lifetime test"
  description = %s
  oauth2 = {
    %s
  }
}

data "keycard_zone" "test" {
  id = keycard_zone.test.id
}
`, srv.URL, description, oauth2)
	}
	check := func(regularValue, backgroundValue string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(zoneResourceName, "oauth2."+regular, regularValue),
			resource.TestCheckResourceAttr(zoneResourceName, "oauth2."+background, backgroundValue),
			resource.TestCheckResourceAttr("data.keycard_zone.test", "oauth2."+regular, regularValue),
			resource.TestCheckResourceAttr("data.keycard_zone.test", "oauth2."+background, backgroundValue),
		)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("", "null"),
				Check:  check("86400", "7776000"),
			},
			{
				Config: config(regular+" = 3600", "null"),
				Check:  check("3600", "7776000"),
			},
			{
				Config: config(regular+" = 86400\n"+background+" = 31536000", "null"),
				Check:  check("86400", "31536000"),
			},
			{
				Config: config(regular+" = 172800", "null"),
				Check:  check("172800", "31536000"),
			},
			{
				Config: config("", "null"),
				Check:  check("172800", "31536000"),
			},
			{
				Config: config("", `"Updated description"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(zoneResourceName, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(zoneResourceName, tfjsonpath.New("oauth2").AtMapKey(regular), knownvalue.Int64Exact(172800)),
						plancheck.ExpectKnownValue(zoneResourceName, tfjsonpath.New("oauth2").AtMapKey(background), knownvalue.Int64Exact(31536000)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(zoneResourceName, "description", "Updated description"),
					check("172800", "31536000"),
				),
			},
		},
	})
}

func TestZoneSessionLifetimeValidation(t *testing.T) {
	for _, tc := range []struct {
		field string
		value int
	}{
		{field: "session_max_lifetime_seconds", value: 3599},
		{field: "background_session_max_lifetime_seconds", value: 31536001},
	} {
		t.Run(tc.field, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: fmt.Sprintf(`
resource "keycard_zone" "test" {
  name = "Lifetime test"
  oauth2 = {
    %s = %d
  }
}
`, tc.field, tc.value),
					ExpectError: regexp.MustCompile(tc.field + `\s+value must be\s+between 3600 and\s+31536000`),
				}},
			})
		})
	}
}
