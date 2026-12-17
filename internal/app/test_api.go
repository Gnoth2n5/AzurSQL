package app

import (
	"context"

	"azursql/internal/services"
	"azursql/internal/sqlparse"
	"azursql/internal/storage"
)

// TestAPI exposes PL/SQL Test Window (binds, SYS_REFCURSOR, DBMS_OUTPUT) and Explain Plan (F5)
// operations to the Wails frontend.
type TestAPI struct {
	ctx  context.Context
	test *services.TestService
	plan *services.PlanService
}

func NewTestAPI(test *services.TestService, plan *services.PlanService) *TestAPI {
	return &TestAPI{test: test, plan: plan}
}

func (a *TestAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *TestAPI) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *TestAPI) ExtractBinds(script string) []string {
	return sqlparse.ExtractBindVariables(script)
}

func (a *TestAPI) GenerateTestScript(tabID, owner, packageName, objectName, overload string) (services.GeneratedTestScript, error) {
	return a.test.GenerateTestScript(a.bgCtx(), tabID, owner, packageName, objectName, overload)
}

func (a *TestAPI) ExecuteTest(req services.TestExecuteRequest) (services.TestExecuteResponse, error) {
	return a.test.ExecuteTest(a.bgCtx(), req)
}

func (a *TestAPI) CancelTestTab(tabID string) {
	a.test.CancelTab(tabID)
}

func (a *TestAPI) LoadBindValues(scriptKey string) ([]storage.BindValueRecord, error) {
	return a.test.LoadBindValues(scriptKey)
}

func (a *TestAPI) ExplainPlan(tabID, sqlText string) (services.ExplainPlanResult, error) {
	return a.plan.Explain(a.bgCtx(), tabID, sqlText)
}

func (a *TestAPI) SavePlanSnapshot(name, sqlText string, plan services.ExplainPlanResult) (storage.PlanSnapshotRecord, error) {
	return a.plan.SaveSnapshot(name, sqlText, plan)
}

func (a *TestAPI) ListPlanSnapshots() ([]storage.PlanSnapshotRecord, error) {
	return a.plan.ListSnapshots(50)
}

func (a *TestAPI) DeletePlanSnapshot(id int64) error {
	return a.plan.DeleteSnapshot(id)
}
