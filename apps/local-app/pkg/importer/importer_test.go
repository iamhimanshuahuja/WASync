package importer

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestCSVWithHeaderAndSemicolons(t *testing.T) {
	s, err := Parse("c.csv", []byte("\xef\xbb\xbfName;Mobile;City\nAsha;98765 43210;Pune\n\n;;\nRavi;+91 99999 00000;Delhi\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Headers) != 3 || s.Headers[1] != "Mobile" || s.Total != 2 || s.Rows[1][2] != "Delhi" {
		t.Fatalf("%+v", s)
	}
}

func TestCSVWithoutHeader(t *testing.T) {
	s, _ := Parse("c.txt", []byte("+919876543210,Asha\n+919999900000,Ravi"))
	if s.Headers[0] != "Column 1" || s.Total != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestXLSX(t *testing.T) {
	f := excelize.NewFile()
	f.SetSheetRow("Sheet1", "A1", &[]any{"Phone", "Name", "Plan"})
	f.SetSheetRow("Sheet1", "A2", &[]any{9876543210, "Asha", "Gold"})
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		t.Fatal(err)
	}
	s, err := Parse("list.xlsx", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if s.Headers[2] != "Plan" || s.Rows[0][0] != "9876543210" || s.Rows[0][1] != "Asha" {
		t.Fatalf("%+v", s)
	}
}

func TestUnsupported(t *testing.T) {
	if _, err := Parse("x.pdf", nil); err != ErrUnsupported {
		t.Fatal(err)
	}
}
