package sqlparse

import "testing"

func TestExtractProgramHeader(t *testing.T) {
	cases := []struct {
		name     string
		sql      string
		ok       bool
		owner    string
		objType  string
		objName  string
	}{
		{
			name:    "PackageBodyWithCommentsAndOwner",
			sql:     "-- leading comment\nCREATE OR REPLACE EDITIONABLE PACKAGE BODY lms6g1.\"Pkg_Demo\" IS\nBEGIN NULL;\nEND;",
			ok:      true,
			owner:   "LMS6G1",
			objType: "PACKAGE BODY",
			objName: "Pkg_Demo",
		},
		{
			name:    "PackageSpec",
			sql:     "CREATE OR REPLACE PACKAGE pkg_orders AS\n  PROCEDURE run_it;\nEND pkg_orders;",
			ok:      true,
			owner:   "",
			objType: "PACKAGE",
			objName: "PKG_ORDERS",
		},
		{
			name:    "ForceView",
			sql:     "CREATE OR REPLACE FORCE VIEW app.v_orders AS SELECT * FROM orders;",
			ok:      true,
			owner:   "APP",
			objType: "VIEW",
			objName: "V_ORDERS",
		},
		{
			name:    "PlainSelect",
			sql:     "SELECT * FROM dual;",
			ok:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ExtractProgramHeader(tc.sql)
			if ok != tc.ok {
				t.Fatalf("ExtractProgramHeader ok=%v want=%v (%+v)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if got.Owner != tc.owner || got.ObjectType != tc.objType || got.ObjectName != tc.objName {
				t.Fatalf("got %+v, want owner=%q type=%q name=%q", got, tc.owner, tc.objType, tc.objName)
			}
		})
	}
}

func TestPrepareDDLForExec(t *testing.T) {
	proc := "CREATE OR REPLACE PROCEDURE p_test IS\nBEGIN\n  NULL;\nEND;\n/\n"
	gotProc := PrepareDDLForExec(proc, "PROCEDURE")
	wantProc := "CREATE OR REPLACE PROCEDURE p_test IS\nBEGIN\n  NULL;\nEND;"
	if gotProc != wantProc {
		t.Fatalf("proc mismatch:\ngot:\n%s\nwant:\n%s", gotProc, wantProc)
	}

	vw := "CREATE OR REPLACE FORCE VIEW v_test AS\nSELECT 1 AS c FROM DUAL;\n/"
	gotVw := PrepareDDLForExec(vw, "VIEW")
	wantVw := "CREATE OR REPLACE FORCE VIEW v_test AS\nSELECT 1 AS c FROM DUAL"
	if gotVw != wantVw {
		t.Fatalf("view mismatch:\ngot:\n%s\nwant:\n%s", gotVw, wantVw)
	}
}

func TestSplitProgramSections(t *testing.T) {
	pck := `CREATE OR REPLACE PACKAGE pkg_demo AS
  PROCEDURE p1(p_id IN NUMBER);
END pkg_demo;
/
CREATE OR REPLACE PACKAGE BODY pkg_demo AS
  PROCEDURE p1(p_id IN NUMBER) IS
  BEGIN
    NULL;
  END p1;
END pkg_demo;
/`
	spec, body, hasBody := SplitProgramSections(pck)
	if !hasBody {
		t.Fatalf("expected hasBody=true")
	}
	if h, ok := ExtractProgramHeader(spec); !ok || h.ObjectType != "PACKAGE" {
		t.Fatalf("unexpected spec header: ok=%v %+v\nspec=%s", ok, h, spec)
	}
	if h, ok := ExtractProgramHeader(body); !ok || h.ObjectType != "PACKAGE BODY" {
		t.Fatalf("unexpected body header: ok=%v %+v\nbody=%s", ok, h, body)
	}
}

func TestExtractOutline(t *testing.T) {
	body := `CREATE OR REPLACE PACKAGE BODY pkg_demo AS
  -- PROCEDURE fake_in_comment IS BEGIN NULL; END;
  TYPE t_rec IS RECORD (id NUMBER, type VARCHAR2(10));
  SUBTYPE t_id IS NUMBER;
  CURSOR c_rows(p_org VARCHAR2) IS SELECT * FROM dual WHERE dummy = 'PROCEDURE x';

  PROCEDURE do_work(p_id IN NUMBER, p_name OUT VARCHAR2) IS
    v_msg VARCHAR2(100) := 'FUNCTION ignore_me';
  BEGIN
    NULL;
  END do_work;

  FUNCTION calc_total(p_a NUMBER) RETURN NUMBER IS
  BEGIN
    RETURN p_a;
  END calc_total;
END pkg_demo;`

	items := ExtractOutline(body, "body")
	if len(items) < 5 {
		t.Fatalf("expected at least 5 outline items, got %+v", items)
	}
	kinds := map[string]OutlineItem{}
	for _, it := range items {
		kinds[it.Name] = it
	}
	for _, must := range []string{"PKG_DEMO", "T_REC", "T_ID", "C_ROWS", "DO_WORK", "CALC_TOTAL"} {
		if _, ok := kinds[must]; !ok {
			t.Fatalf("missing outline item %s in %+v", must, items)
		}
	}
	if _, bad := kinds["FAKE_IN_COMMENT"]; bad {
		t.Fatalf("comment leaked into outline: %+v", bad)
	}
	if _, bad := kinds["IGNORE_ME"]; bad {
		t.Fatalf("string literal leaked into outline: %+v", bad)
	}
	if kinds["CALC_TOTAL"].Section != "body" || kinds["CALC_TOTAL"].Line <= 10 {
		t.Fatalf("unexpected CALC_TOTAL metadata: %+v", kinds["CALC_TOTAL"])
	}
}
