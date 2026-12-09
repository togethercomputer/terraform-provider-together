package internal_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/togethercomputer/terraform-provider-together/internal"
)

func TestProviderSchemaLoads(t *testing.T) {
	t.Parallel()

	server, err := providerserver.NewProtocol6WithError(internal.NewProvider("test")())()
	if err != nil {
		t.Fatalf("NewProtocol6WithError: %v", err)
	}

	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	for _, d := range resp.Diagnostics {
		if d != nil && d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("GetProviderSchema diagnostics: %v", resp.Diagnostics)
		}
	}

	for name, rs := range resp.ResourceSchemas {
		if rs == nil {
			continue
		}
		assertNoRequiredComputed(t, "resource "+name, rs.Block)
	}
	for name, ds := range resp.DataSourceSchemas {
		if ds == nil {
			continue
		}
		assertNoRequiredComputed(t, "data "+name, ds.Block)
	}

	for _, want := range []string{
		"tg_endpoint",
		"tg_endpoint_deployment",
		"tg_model",
	} {
		if _, ok := resp.ResourceSchemas[want]; !ok {
			t.Errorf("missing resource schema %q", want)
		}
	}
	if _, ok := resp.ResourceSchemas["tg_endpoint_traffic_split"]; ok {
		t.Errorf("tg_endpoint_traffic_split must be removed; use traffic_weight on tg_endpoint_deployment")
	}

	dep := resp.ResourceSchemas["tg_endpoint_deployment"]
	tw := findAttr(dep.Block, "traffic_weight")
	if tw == nil {
		t.Errorf("tg_endpoint_deployment: missing traffic_weight attribute")
	} else if !tw.Required || tw.Optional || tw.Computed {
		t.Errorf("tg_endpoint_deployment.traffic_weight: want Required-only, got required=%v optional=%v computed=%v",
			tw.Required, tw.Optional, tw.Computed)
	}
	for _, want := range []string{
		"placement",
		"config",
		"max_concurrent_requests_per_replica",
		"inactive_timeout",
		"autoscaling",
	} {
		if findAttr(dep.Block, want) == nil {
			t.Errorf("tg_endpoint_deployment: missing attribute %q", want)
		}
	}
	pl := findAttr(dep.Block, "placement")
	if pl != nil {
		if pl.Required || !pl.Optional {
			t.Errorf("tg_endpoint_deployment.placement: want Optional (not Required), got required=%v optional=%v computed=%v",
				pl.Required, pl.Optional, pl.Computed)
		}
		if pl.Computed {
			t.Errorf("tg_endpoint_deployment.placement: omit = API default — must not be Computed")
		}
	}
	as := findNestedBlock(dep.Block, "autoscaling")
	if as == nil {
		// Nested attributes may appear as Attribute with NestedType rather than BlockTypes.
		asAttr := findAttr(dep.Block, "autoscaling")
		if asAttr == nil || asAttr.NestedType == nil {
			t.Errorf("tg_endpoint_deployment.autoscaling: missing nested schema")
		} else {
			for _, want := range []string{
				"min_replicas", "max_replicas",
				"scale_up_window", "scale_down_window", "scale_to_zero_window",
				"scaling_metrics", "scale_up", "scale_down",
			} {
				if findNestedAttr(asAttr.NestedType, want) == nil {
					t.Errorf("tg_endpoint_deployment.autoscaling: missing %q", want)
				}
			}
		}
	}

	// Endpoint + model keep Required name. Deployment uses optional+computed
	// PreferConfigured `name` base (API gets name-<suffix>; omit → td-<suffix> + swap).
	// PreferConfigured / plan modifiers keep state aligned; qualified_name /
	// etag / active_rollout_id / endpoint_type stay out of the schema.
	// visibility is optional on endpoint only.
	removedEverywhere := []string{"qualified_name", "active_rollout_id", "endpoint_type", "etag"}
	for _, rname := range []string{
		"tg_endpoint",
		"tg_model",
	} {
		rs := resp.ResourceSchemas[rname]
		nameAttr := findAttr(rs.Block, "name")
		if nameAttr == nil {
			t.Errorf("%s: missing name attribute", rname)
			continue
		}
		if !nameAttr.Required || nameAttr.Computed || nameAttr.Optional {
			t.Errorf("%s.name: want Required-only, got required=%v optional=%v computed=%v",
				rname, nameAttr.Required, nameAttr.Optional, nameAttr.Computed)
		}
		for _, gone := range removedEverywhere {
			if findAttr(rs.Block, gone) != nil {
				t.Errorf("%s: attribute %q must be removed (etag lives in private state)", rname, gone)
			}
		}
	}
	depName := findAttr(dep.Block, "name")
	if depName == nil {
		t.Errorf("tg_endpoint_deployment: missing name attribute")
	} else if depName.Required || !depName.Optional || !depName.Computed {
		t.Errorf("tg_endpoint_deployment.name: want Optional+Computed (PreferConfigured base or managed final), got required=%v optional=%v computed=%v",
			depName.Required, depName.Optional, depName.Computed)
	}
	if findAttr(dep.Block, "name_prefix") != nil {
		t.Errorf("tg_endpoint_deployment: name_prefix must be removed (single name field only)")
	}
	for _, gone := range removedEverywhere {
		if findAttr(dep.Block, gone) != nil {
			t.Errorf("tg_endpoint_deployment: attribute %q must be removed (etag lives in private state)", gone)
		}
	}

	ep := resp.ResourceSchemas["tg_endpoint"]
	vis := findAttr(ep.Block, "visibility")
	if vis == nil {
		t.Errorf("tg_endpoint: missing optional visibility attribute")
	} else if vis.Required || !vis.Optional || !vis.Computed {
		t.Errorf("tg_endpoint.visibility: want Optional+Computed, got required=%v optional=%v computed=%v",
			vis.Required, vis.Optional, vis.Computed)
	}
	ipAllow := findAttr(ep.Block, "ip_allowlist")
	if ipAllow == nil {
		t.Errorf("tg_endpoint: missing optional ip_allowlist attribute")
	} else if ipAllow.Required || !ipAllow.Optional || !ipAllow.Computed {
		t.Errorf("tg_endpoint.ip_allowlist: want Optional+Computed, got required=%v optional=%v computed=%v",
			ipAllow.Required, ipAllow.Optional, ipAllow.Computed)
	}
	for _, rname := range []string{"tg_endpoint_deployment", "tg_model"} {
		if findAttr(resp.ResourceSchemas[rname].Block, "visibility") != nil {
			t.Errorf("%s: attribute visibility must remain removed", rname)
		}
		if findAttr(resp.ResourceSchemas[rname].Block, "ip_allowlist") != nil {
			t.Errorf("%s: attribute ip_allowlist must remain removed", rname)
		}
	}

	epDS := resp.DataSourceSchemas["tg_endpoint"]
	if epDS != nil {
		for _, gone := range removedEverywhere {
			if findAttr(epDS.Block, gone) != nil {
				t.Errorf("data tg_endpoint: attribute %q must be removed", gone)
			}
		}
		dsVis := findAttr(epDS.Block, "visibility")
		if dsVis == nil {
			t.Errorf("data tg_endpoint: missing computed visibility attribute")
		} else if !dsVis.Computed || dsVis.Required || dsVis.Optional {
			t.Errorf("data tg_endpoint.visibility: want Computed-only, got required=%v optional=%v computed=%v",
				dsVis.Required, dsVis.Optional, dsVis.Computed)
		}
		dsIP := findAttr(epDS.Block, "ip_allowlist")
		if dsIP == nil {
			t.Errorf("data tg_endpoint: missing computed ip_allowlist attribute")
		} else if !dsIP.Computed || dsIP.Required || dsIP.Optional {
			t.Errorf("data tg_endpoint.ip_allowlist: want Computed-only, got required=%v optional=%v computed=%v",
				dsIP.Required, dsIP.Optional, dsIP.Computed)
		}
	}
}

func assertNoRequiredComputed(t *testing.T, path string, block *tfprotov6.SchemaBlock) {
	t.Helper()
	if block == nil {
		return
	}
	for _, attr := range block.Attributes {
		if attr.Required && attr.Computed {
			t.Errorf("%s.%s: Required+Computed is forbidden by Plugin Framework", path, attr.Name)
		}
	}
	for _, nb := range block.BlockTypes {
		assertNoRequiredComputed(t, path+"."+nb.TypeName, nb.Block)
	}
}

func findAttr(block *tfprotov6.SchemaBlock, name string) *tfprotov6.SchemaAttribute {
	if block == nil {
		return nil
	}
	for _, attr := range block.Attributes {
		if attr.Name == name {
			return attr
		}
	}
	return nil
}

func findNestedBlock(block *tfprotov6.SchemaBlock, name string) *tfprotov6.SchemaNestedBlock {
	if block == nil {
		return nil
	}
	for _, nb := range block.BlockTypes {
		if nb.TypeName == name {
			return nb
		}
	}
	return nil
}

func findNestedAttr(obj *tfprotov6.SchemaObject, name string) *tfprotov6.SchemaAttribute {
	if obj == nil {
		return nil
	}
	for _, attr := range obj.Attributes {
		if attr.Name == name {
			return attr
		}
	}
	return nil
}
