package go_ora_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
)

func TestLongRawMerge(t *testing.T) {
	dsn := os.Getenv("GO_ORA_TEST_DSN")
	if dsn == "" {
		t.Skip("set GO_ORA_TEST_DSN to run the Oracle integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := sql.Open("oracle", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	table := fmt.Sprintf("GO_ORA_LONG_RAW_%d", time.Now().UnixNano()%1000000000)
	if _, err := db.ExecContext(ctx, "CREATE TABLE "+table+" (id NUMBER PRIMARY KEY, payload LONG RAW)"); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), "DROP TABLE "+table+" PURGE")

	query := "MERGE INTO " + table +
		" t USING (SELECT :id id FROM dual) s ON (t.id=s.id)" +
		" WHEN MATCHED THEN UPDATE SET t.payload=:payload" +
		" WHEN NOT MATCHED THEN INSERT(id,payload) VALUES(s.id,:payload)"
	nextID := 0
	check := func(t *testing.T, id int, want []byte) {
		t.Helper()
		var got []byte
		if err := db.QueryRowContext(ctx, "SELECT payload FROM "+table+" WHERE id=:1", id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("id %d: got %d bytes, want %d bytes, data differs", id, len(got), len(want))
		}
	}
	for _, prepared := range []bool{false, true} {
		t.Run(fmt.Sprintf("prepared_%v", prepared), func(t *testing.T) {
			exec := func(args ...any) (sql.Result, error) {
				return db.ExecContext(ctx, query, args...)
			}
			if prepared {
				stmt, err := db.PrepareContext(ctx, query)
				if err != nil {
					t.Fatal(err)
				}
				defer stmt.Close()
				exec = func(args ...any) (sql.Result, error) { return stmt.ExecContext(ctx, args...) }
			}
			for _, size := range []int{32767, 32768, 65536, 5, 32768, 0} {
				nextID++
				id := nextID
				payload := bytes.Repeat([]byte{byte(id)}, size)
				for _, matched := range []bool{false, true} {
					if matched {
						payload = bytes.Repeat([]byte{byte(id + 32)}, size)
					}
					result, err := exec(sql.Named("id", id), sql.Named("payload", payload))
					if err != nil {
						t.Fatalf("size %d, matched %v: %v", size, matched, err)
					}
					if affected, err := result.RowsAffected(); err != nil || affected != 1 {
						t.Fatalf("rows affected %d, error %v", affected, err)
					}
					check(t, id, payload)
				}
			}
		})
	}
	t.Run("array", func(t *testing.T) {
		ids := []any{100, 101, 102}
		payloads := []any{
			bytes.Repeat([]byte{0xAB}, 32768),
			bytes.Repeat([]byte{0xCD}, 65536),
			bytes.Repeat([]byte{0xEF}, 40000),
		}
		for _, matched := range []bool{false, true} {
			if matched {
				payloads[0], payloads[2] = payloads[2], payloads[0]
			}
			_, err := db.ExecContext(ctx, query,
				sql.Named("id", go_ora.NewBatch(ids)),
				sql.Named("payload", go_ora.NewBatch(payloads)))
			if err != nil {
				t.Fatalf("matched %v: %v", matched, err)
			}
			for i, id := range ids {
				check(t, id.(int), payloads[i].([]byte))
			}
		}
		// The middle row matches and the last row must still be inserted
		// after the server asks to replay the middle row's LONG data.
		ids = []any{103, 100, 104}
		_, err := db.ExecContext(ctx, query,
			sql.Named("id", go_ora.NewBatch(ids)),
			sql.Named("payload", go_ora.NewBatch(payloads)))
		if err != nil {
			t.Fatal(err)
		}
		for i, id := range ids {
			check(t, id.(int), payloads[i].([]byte))
		}
	})
	t.Run("forced_LONG_RAW_array", func(t *testing.T) {
		for _, prepared := range []bool{false, true} {
			t.Run(fmt.Sprintf("prepared_%v", prepared), func(t *testing.T) {
				exec := func(args ...any) (sql.Result, error) { return db.ExecContext(ctx, query, args...) }
				if prepared {
					stmt, err := db.PrepareContext(ctx, query)
					if err != nil {
						t.Fatal(err)
					}
					defer stmt.Close()
					exec = func(args ...any) (sql.Result, error) { return stmt.ExecContext(ctx, args...) }
				}
				ids := []any{200, 201, 202, 203, 204, 205}
				payloads := []any{
					go_ora.LongRawData{Data: []byte{0, 255}},
					go_ora.LongRawData{Data: []byte{0xAA}},
					go_ora.LongRawData{Data: bytes.Repeat([]byte{0xAB}, 32768)},
					go_ora.LongRawData{Data: bytes.Repeat([]byte{0xCD}, 32767)},
					go_ora.LongRawData{Data: bytes.Repeat([]byte{0xEF}, 65536)},
					go_ora.LongRawData{Data: []byte{0xFE, 0}},
				}
				for round := 0; round < 4; round++ {
					if round == 1 {
						// Alternate insert/update branches and replay positions.
						ids = []any{206, 200, 207, 201, 208, 205}
					} else if round == 2 {
						for i := range payloads {
							payloads[i] = go_ora.LongRawData{}
						}
					} else if round == 3 {
						for i := range payloads {
							payloads[i] = go_ora.LongRawData{Data: []byte{byte(i), 255}}
						}
						payloads[1] = go_ora.LongRawData{Data: bytes.Repeat([]byte{0xFC}, 65536)}
					}
					result, err := exec(sql.Named("id", go_ora.NewBatch(ids)), sql.Named("payload", go_ora.NewBatch(payloads)))
					if err != nil {
						t.Fatalf("round %d: %v", round, err)
					}
					if affected, err := result.RowsAffected(); err != nil || affected != int64(len(ids)) {
						t.Fatalf("round %d: rows affected %d, error %v", round, affected, err)
					}
					for i, id := range ids {
						check(t, id.(int), payloads[i].(go_ora.LongRawData).Data)
					}
				}
			})
		}
	})
}
