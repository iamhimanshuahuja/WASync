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

// A sheet that is only a column of numbers (no header, numeric cells).
func TestXLSXNumbersOnly(t *testing.T) {
	f := excelize.NewFile()
	f.SetCellValue("Sheet1", "A1", 9413232225)
	f.SetCellValue("Sheet1", "A2", 919876543210)
	f.SetCellFloat("Sheet1", "A3", 919999900000, -1, 64)
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		t.Fatal(err)
	}
	s, err := Parse("numbers.xlsx", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Headers) != 1 || s.Headers[0] != "Column 1" || s.Total != 3 {
		t.Fatalf("%+v", s)
	}
	for i, want := range []string{"9413232225", "919876543210", "919999900000"} {
		if s.Rows[i][0] != want {
			t.Fatalf("row %d = %q, want %q", i, s.Rows[i][0], want)
		}
	}
}

// Numbers-only CSV, and a header row followed by extra detail columns.
func TestCSVNumbersOnlyAndDetails(t *testing.T) {
	s, _ := Parse("n.csv", []byte("9413232225\n98765 43210\n"))
	if s.Headers[0] != "Column 1" || s.Total != 2 {
		t.Fatalf("%+v", s)
	}
	s, _ = Parse("d.csv", []byte("Mobile,Name,City,Due Amount\n9413232225,Asha,Jaipur,1200\n"))
	if len(s.Headers) != 4 || s.Headers[3] != "Due Amount" || s.Rows[0][2] != "Jaipur" {
		t.Fatalf("%+v", s)
	}
}
