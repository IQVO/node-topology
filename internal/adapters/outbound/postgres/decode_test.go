package postgres

import (
	"strings"
	"testing"
)

func TestStoredDecodeErrorsNeverQuoteTheDocument(t *testing.T) {
	var dst struct {
		N int `json:"n"`
	}
	for _, doc := range []string{`{"n": 918273645918273645918}`, `{"n": "Zoe"}`, `Zoe`} {
		err := unmarshalStored([]byte(doc), &dst)
		if err == nil {
			t.Fatalf("%s: want an error", doc)
		}
		for _, leak := range []string{"918273645", "Zoe", "'Z'"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: error quotes the document: %v", doc, err)
			}
		}
	}
	if err := unmarshalStored([]byte(`{"n": 1}`), &dst); err != nil || dst.N != 1 {
		t.Fatalf("valid document: %v %d", err, dst.N)
	}
}
