package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/otuschhoff/csspdf/internal/pdfdump"
)

func TestLoadOfficeSuiteCatalogDefinesTwentyUniqueCases(t *testing.T) {
	baseDir, err := resolveOfficeSuiteBaseDir()
	if err != nil {
		t.Fatalf("resolve suite: %v", err)
	}
	catalog, err := loadOfficeSuiteCatalog(baseDir)
	if err != nil {
		t.Fatalf("load suite: %v", err)
	}
	if got := len(sortedOfficeSuiteIDs(catalog.Cases)); got != 20 {
		t.Fatalf("case count = %d, want 20", got)
	}
}

func TestRunOfficeSuiteRendersImageCase(t *testing.T) {
	outputDir := t.TempDir()
	if exitCode := runGenExample("csspdf gen-example", []string{"office-suite", "-case", "04-receipt", "-o", outputDir}, &bytes.Buffer{}, &bytes.Buffer{}); exitCode != 0 {
		t.Fatalf("Run exit code = %d, want 0", exitCode)
	}
	info, err := os.Stat(filepath.Join(outputDir, "04-receipt.pdf"))
	if err != nil {
		t.Fatalf("stat receipt: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("rendered receipt is empty")
	}
}

func TestRunOfficeSuiteVerifiesExpectedFailure(t *testing.T) {
	if exitCode := runGenExample("csspdf gen-example", []string{"office-suite", "-case", "18-invalid-font-size", "-o", t.TempDir()}, &bytes.Buffer{}, &bytes.Buffer{}); exitCode != 0 {
		t.Fatalf("Run exit code = %d, want 0 for caught expected failure", exitCode)
	}
}

func TestListOfficeSuiteCasesLabelsOutcomes(t *testing.T) {
	var output bytes.Buffer
	listOfficeSuiteCases(&output, []officeSuiteCase{
		{ID: "renders", Complexity: "simple", Title: "Success"},
		{ID: "fails", Complexity: "fault", Title: "Failure", ExpectedError: "expected"},
	})
	if got := output.String(); !strings.Contains(got, "renders") || !strings.Contains(got, "expected error") {
		t.Fatalf("list output = %q", got)
	}
}

func TestRunOfficeSuitePreservesBlockUnorderedListsInAgendaAndEULA(t *testing.T) {
	outputDir := t.TempDir()
	for _, tc := range []struct {
		caseID string
		want   string
	}{
		{caseID: "03-meeting-agenda", want: "Read the finance scenario paper."},
		{caseID: "14-eula", want: "Use is limited to purchased environments"},
	} {
		if code := runGenExample("csspdf gen-example", []string{"office-suite", "-case", tc.caseID, "-o", outputDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != 0 {
			t.Fatalf("office-suite %s exit code = %d, want 0", tc.caseID, code)
		}
		var dumped bytes.Buffer
		pdfPath := filepath.Join(outputDir, tc.caseID+".pdf")
		if err := pdfdump.DumpPDFTo(pdfPath, &dumped, pdfdump.DefaultLimits()); err != nil {
			t.Fatalf("DumpPDFTo(%s) failed: %v", tc.caseID, err)
		}
		if !strings.Contains(dumped.String(), tc.want) {
			t.Fatalf("office-suite %s PDF missing <ul><li> text %q", tc.caseID, tc.want)
		}
	}
}
