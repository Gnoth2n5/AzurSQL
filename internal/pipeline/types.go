package pipeline

import "azursql/internal/importer"

// ParamKind defines how a runtime parameter is validated and rendered into SQL.
type ParamKind string

const (
	ParamString     ParamKind = "string"
	ParamNumber     ParamKind = "number"
	ParamCSVStrings ParamKind = "csv_strings"
	ParamRaw        ParamKind = "raw"
)

// StepType identifies the behavior of a pipeline step.
type StepType string

const (
	StepSelect       StepType = "select"
	StepImportFile   StepType = "import_file"
	StepExport       StepType = "export"
	StepBatchExport  StepType = "batch_export"
	StepDML          StepType = "dml"
	StepPLSQL        StepType = "plsql"
	StepCondition    StepType = "condition"
	StepManualCommit StepType = "manual_commit"
)

// Reuse shared pure-Go importer types so Pipeline and standalone Import stay in sync.
type (
	ImportColumnMap      = importer.ColumnMap
	ImportPreviewRequest = importer.PreviewRequest
	ImportPreviewResult  = importer.PreviewResult
	ImportBuildRequest   = importer.BuildRequest
	ImportBuildResult    = importer.BuildResult
)

// ParamDef describes an input parameter collected before running a pipeline.
type ParamDef struct {
	Key          string    `json:"key"`
	Label        string    `json:"label"`
	Kind         ParamKind `json:"kind"`
	DefaultValue string    `json:"defaultValue"`
}

// StepDef configures one step in a linear Task Pipeline runbook.
type StepDef struct {
	ID                string   `json:"id"`
	Type              StepType `json:"type"`
	Name              string   `json:"name"`
	Enabled           bool     `json:"enabled"`
	SQL               string   `json:"sql,omitempty"`
	StopIfEmpty       bool     `json:"stopIfEmpty,omitempty"`
	ExportFormat      string   `json:"exportFormat,omitempty"`
	ExportDir         string   `json:"exportDir,omitempty"`
	ExportTemplate    string   `json:"exportTemplate,omitempty"`
	SourceStepID      string   `json:"sourceStepId,omitempty"`
	ContinueOnError   bool     `json:"continueOnError,omitempty"`
	BatchFileMode     string   `json:"batchFileMode,omitempty"` // combined | per_query
	SkipEmpty         *bool    `json:"skipEmpty,omitempty"`
	UnsafeGuard       bool     `json:"unsafeGuard,omitempty"`
	AutoRollback      bool     `json:"autoRollback,omitempty"`
	RequireCheckOnPrd bool     `json:"requireCheckOnPrd,omitempty"`
	EnableDbmsOutput  bool     `json:"enableDbmsOutput,omitempty"`

	// Import Excel/CSV step fields
	ImportFilePath    string            `json:"importFilePath,omitempty"`
	ImportSheet       string            `json:"importSheet,omitempty"`
	ImportDelimiter   string            `json:"importDelimiter,omitempty"`
	ImportHasHeader   *bool             `json:"importHasHeader,omitempty"`
	ImportTrimValues  bool              `json:"importTrimValues,omitempty"`
	ImportTargetMode    string            `json:"importTargetMode,omitempty"` // table | param
	ImportTargetOwner   string            `json:"importTargetOwner,omitempty"`
	ImportTargetTable   string            `json:"importTargetTable,omitempty"`
	ImportTargetParam   string            `json:"importTargetParam,omitempty"`
	ImportDuplicateMode string            `json:"importDuplicateMode,omitempty"` // normal | overwrite | ignore
	ImportBatchSize     int               `json:"importBatchSize,omitempty"`
	ImportColumns       []ImportColumnMap `json:"importColumns,omitempty"`

	// Condition Gate step fields
	ConditionSourceStepID string `json:"conditionSourceStepId,omitempty"`
	ConditionMetric       string `json:"conditionMetric,omitempty"`   // rowCount | rowsAffected | importedRows | firstCell
	ConditionOperator     string `json:"conditionOperator,omitempty"` // > | >= | == | != | < | <= | contains | is_empty
	ConditionValue        string `json:"conditionValue,omitempty"`
	ConditionFailMessage  string `json:"conditionFailMessage,omitempty"`
}

// Definition is a saved Task Pipeline stored as an isolated JSON file.
type Definition struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Params      []ParamDef `json:"params"`
	Steps       []StepDef  `json:"steps"`
	UpdatedAt   string     `json:"updatedAt,omitempty"`
}

// ListResult holds valid pipeline definitions alongside warnings for skipped files.
type ListResult struct {
	Pipelines []Definition `json:"pipelines"`
	Warnings  []string     `json:"warnings,omitempty"`
}

// UnsafeCheckResult reports whether a DML statement appears destructive or unscoped.
type UnsafeCheckResult struct {
	Unsafe bool   `json:"unsafe"`
	Reason string `json:"reason,omitempty"`
}

// DefaultStarterDefinition returns a clean English 5-step CR starter template.
func DefaultStarterDefinition() Definition {
	sampleSelect := "SELECT plant, item_code, status, updated_at\n" +
		"FROM target_table\n" +
		"WHERE plant = :PLANT\n" +
		"  AND item_code IN (:KEY_LIST)\n" +
		"ORDER BY item_code"

	return Definition{
		ID:          "cr-change-template",
		Name:        "CR — Safe Update Template",
		Description: "Check before change, back up to Excel, apply uncommitted update, query after change, and pause for manual review before Commit.",
		Params: []ParamDef{
			{Key: "TICKET_NO", Label: "Ticket / CR", Kind: ParamString, DefaultValue: "CR-2026-0001"},
			{Key: "PLANT", Label: "Plant", Kind: ParamString, DefaultValue: "F6G3"},
			{Key: "KEY_LIST", Label: "Key List", Kind: ParamCSVStrings, DefaultValue: "ITEM_001, ITEM_002"},
			{Key: "NEW_VALUE", Label: "New Value", Kind: ParamNumber, DefaultValue: "1"},
		},
		Steps: []StepDef{
			{
				ID:          "s1",
				Type:        StepSelect,
				Name:        "Check Before",
				Enabled:     true,
				SQL:         sampleSelect,
				StopIfEmpty: true,
			},
			{
				ID:             "s2",
				Type:           StepExport,
				Name:           "Backup Excel",
				Enabled:        true,
				SourceStepID:   "s1",
				ExportFormat:   "xlsx",
				ExportTemplate: "{{TICKET_NO}}_BEFORE_{{date}}.xlsx",
			},
			{
				ID:      "s3",
				Type:    StepDML,
				Name:    "Update Data",
				Enabled: true,
				SQL: "UPDATE target_table\n" +
					"SET status = :NEW_VALUE,\n" +
					"    updated_at = SYSDATE\n" +
					"WHERE plant = :PLANT\n" +
					"  AND item_code IN (:KEY_LIST)",
				UnsafeGuard:  true,
				AutoRollback: true,
			},
			{
				ID:          "s4",
				Type:        StepSelect,
				Name:        "Query After Change",
				Enabled:     true,
				SQL:         sampleSelect,
				StopIfEmpty: false,
			},
			{
				ID:                "s5",
				Type:              StepManualCommit,
				Name:              "Manual Review & Commit",
				Enabled:           true,
				RequireCheckOnPrd: true,
			},
		},
	}
}
