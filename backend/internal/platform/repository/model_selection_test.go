package repository

import (
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestPostgresEmployeeModelSelectionOnlyMarksPiDefault(t *testing.T) {
	db, models, workspace, actor := modelFixture(t)
	ctx := t.Context()
	workspacePi := saveTestModel(t, models, workspace, actor).ID
	workspaceCodex, officialPi, officialCodex := service.NewID(), service.NewID(), service.NewID()
	// Model APIs already prevent marking Codex as default. If the database
	// contains such a flag anyway, do not use it to create a Codex employee.
	reviewExec(t, db, `INSERT INTO platform_model_profiles
 (id,workspace_id,name,protocol,harness,base_url,model_id,version,has_key,credential,credential_revision,vision_status,enabled,validated,is_default,tested_at)
 VALUES($1,$2,'Workspace CX','openai_responses','codex','https://example.test','test',1,false,'',1,'unknown',true,true,true,now())`, workspaceCodex, workspace)
	reviewExec(t, db, `INSERT INTO platform_proxy_models
 (id,name,protocol,harness,base_url,upstream_model_id,credential_ciphertext,input_price_units,output_price_units,enabled,validated,is_default,updated_by)
 VALUES($1,'Official Pi','openai_responses','pi','https://example.test','test','',1,1,true,true,true,$3),
 ($2,'Official CX','openai_responses','codex','https://example.test','test','',1,1,true,true,false,$3)`, officialPi, officialCodex, actor)

	assertSelection := func(wantDefault string) {
		t.Helper()
		page, err := models.Selection(ctx, workspace, actor, 1, 20)
		if err != nil || page.Total != 4 {
			t.Fatalf("selection: %+v, %v", page, err)
		}
		for _, m := range page.Items {
			if m.IsDefault != (m.ID == wantDefault) {
				t.Errorf("model %s default = %t, expected only %q", m.Name, m.IsDefault, wantDefault)
			}
		}
	}
	assertSelection(officialPi)
	reviewExec(t, db, `UPDATE platform_proxy_models SET is_default=false WHERE id=$1`, officialPi)
	reviewExec(t, db, `UPDATE platform_proxy_models SET is_default=true WHERE id=$1`, officialCodex)
	assertSelection("")
	reviewExec(t, db, `UPDATE platform_model_profiles SET is_default=false WHERE id=$1`, workspaceCodex)
	reviewExec(t, db, `UPDATE platform_model_profiles SET is_default=true WHERE id=$1`, workspacePi)
	assertSelection(workspacePi)
}
