package sqlparse

import (
	"reflect"
	"testing"
)

func TestExtractBindVariables(t *testing.T) {
	script := `
-- Comment with :ignored_comment
/* Block comment with :ignored_block */
DECLARE
  v_txt VARCHAR2(200) := ':ignored_in_string';
  v_q   VARCHAR2(200) := q'[SELECT :ignored_q FROM DUAL]';
  "Weird:ident" NUMBER := 1;
BEGIN
  :result := my_pkg.run_proc(
    p_id   => :p_id,
    p_name => :p_name,
    p_dup  => :P_ID,
    p_cur  => :p_cursor$1
  );
  IF :NEW.id IS NOT NULL OR :old.id IS NULL THEN
    NULL;
  END IF;
  UPDATE emp SET sal = :sal_val WHERE empno = :p_id;
END;
`
	got := ExtractBindVariables(script)
	want := []string{"result", "p_id", "p_name", "p_cursor$1", "sal_val"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractBindVariables mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}
