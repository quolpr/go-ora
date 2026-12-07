package go_ora

import (
	"bytes"
	"testing"

	"github.com/sijms/go-ora/v2/network"
)

func TestLongRawDataEncoding(t *testing.T) {
	connection := &Connection{}
	connection.maxLen.raw = 32767
	for _, data := range [][]byte{nil, {}, {0, 255}, make([]byte, 32767), make([]byte, 32768), make([]byte, 65536)} {
		par := ParameterInfo{Value: LongRawData{Data: data}, Direction: Input}
		if err := par.encodeValue(0, connection); err != nil {
			t.Fatal(err)
		}
		if par.DataType != LongRaw || !bytes.Equal(par.BValue, data) {
			t.Fatalf("size %d: type %d, encoded size %d", len(data), par.DataType, len(par.BValue))
		}
	}
}

func TestWriteParsSkipsRepeatedLongBind(t *testing.T) {
	session := network.NewSessionWithInputBufferForDebug(nil)
	stmt := &Stmt{defaultStmt: defaultStmt{
		connection: &Connection{session: session},
		Pars: []ParameterInfo{
			{DataType: NUMBER, BValue: []byte{0xC1, 0x02}},
			{DataType: LongRaw, BValue: []byte{0x00, 0xFF}},
			{DataType: LongRaw, BValue: []byte{0x00, 0xFF}, Flag: 0x80},
		},
	}}
	if err := stmt.writePars(); err != nil {
		t.Fatal(err)
	}
	session.SaveState(nil)
	got := session.LoadState().OutBuffer.Bytes()
	want := []byte{7, 2, 0xC1, 0x02, 2, 0x00, 0xFF}
	if !bytes.Equal(got, want) {
		t.Fatalf("bind bytes %x, want %x", got, want)
	}
}

func TestLongBindRequestHeader(t *testing.T) {
	session := network.NewSessionWithInputBufferForDebug([]byte{3, 1, 2, 1, 1, 1, 2, 0, 0, 0})
	pars := []ParameterInfo{{}, {}}
	header := ResultSet{cols: &pars}
	if err := header.loadHeader(session, true); err != nil {
		t.Fatal(err)
	}
	if header.iteration != 1 || header.rowCount != 2 || header.columnCount != 2 {
		t.Fatalf("unexpected LONG bind header: iteration %d, remaining %d, binds %d",
			header.iteration, header.rowCount, header.columnCount)
	}
}

func TestNewStmt_WithComments(t *testing.T) {
	t.Run("SELECT", func(t *testing.T) {
		querySelectWithComments := `
-- comment #1
  -- comment #2
/* comment #3 */
  /* comment #4 */ select * from dual
`

		stmt := NewStmt(querySelectWithComments, nil)
		if stmt == nil {
			t.Errorf("no stmt returned")
		} else if stmt.stmtType != SELECT {
			t.Errorf("expected stmt.stmtType to be %v but was %v", SELECT, stmt.stmtType)
		}
	})

	t.Run("UPDATE", func(t *testing.T) {
		querySelectWithComments := `
-- comment #1
  -- comment #2
/* comment #3 */
  /* comment #4 */ update foo set bar = 1 where baz = 1
`

		stmt := NewStmt(querySelectWithComments, nil)
		if stmt == nil {
			t.Errorf("no stmt returned")
		} else if stmt.stmtType != DML {
			t.Errorf("expected stmt.stmtType to be %v but was %v", DML, stmt.stmtType)
		}
	})

	t.Run("DECLARE", func(t *testing.T) {
		querySelectWithComments := `
-- comment #1
  -- comment #2
/* comment #3 */
  /* comment #4 */ 
DECLARE
   foo NUMBER := 42;
BEGIN
   INSERT INTO bar VALUES (foo);
END;
`

		stmt := NewStmt(querySelectWithComments, nil)
		if stmt == nil {
			t.Errorf("no stmt returned")
		} else if stmt.stmtType != PLSQL {
			t.Errorf("expected stmt.stmtType to be %v but was %v", PLSQL, stmt.stmtType)
		}
	})
}
