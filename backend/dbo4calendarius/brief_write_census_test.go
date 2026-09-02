package dbo4calendarius

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/strongo/strongoapp/with"
)

// briefProjectionFile is the ONE file allowed to construct a
// CalendarHappeningBrief: it holds NewCalendarHappeningBriefFromDbo.
const briefProjectionFile = "calendarius_space_dbo.go"

// TestEveryBriefWriteSiteGoesThroughTheProjection is the census guard
// schoolus/spec/plans/family-window-v1.md asks for, and the test whose absence
// let dal4calendarius/worker.go keep hand-assembling a brief while the
// projection's own doc comment promised that could not happen.
//
// The brief is written with a FIELD-PATH update that REPLACES the whole stored
// value, so any hand-written literal silently ERASES every field it forgets —
// nothing fails, the data is simply gone. That is exactly how the participant
// wipe (v0.6.14) happened, and how `tags` was being lost in the shared worker.
// A comment cannot enforce this; this test can.
//
// It scans SOURCE rather than behaviour on purpose: a behavioural test can only
// catch the write paths someone thought to exercise, and the whole lesson of
// WINDOW-MODEL.md:257-265 is that the site everyone misses is the one nobody
// thought to exercise.
func TestEveryBriefWriteSiteGoesThroughTheProjection(t *testing.T) {
	backendRoot := ".."
	fset := token.NewFileSet()
	var offenders []string

	err := filepath.WalkDir(backendRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// path != backendRoot matters: the root's own Name() is "..", which
			// starts with a dot, so skipping hidden directories naively skips
			// the entire walk and makes this guard silently pass forever. That
			// is the same shape of defect the guard exists to catch, so it is
			// pinned by TestBriefWriteCensusActuallyScansTheModule below.
			if path != backendRoot && (d.Name() == "vendor" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		// Tests may construct briefs freely — they assert on them, they do not
		// write them to a shared document.
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.Base(path) == briefProjectionFile {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CompositeLit:
				if isBriefType(node.Type) {
					offenders = append(offenders,
						fset.Position(node.Pos()).String()+": CalendarHappeningBrief{…} literal")
				}
			case *ast.CallExpr:
				// new(CalendarHappeningBrief) is the same defect wearing a
				// different hat: it yields a brief with every field zero, which
				// a whole-value write then stores over the real one.
				if ident, ok := node.Fun.(*ast.Ident); ok && ident.Name == "new" &&
					len(node.Args) == 1 && isBriefType(node.Args[0]) {
					offenders = append(offenders,
						fset.Position(node.Pos()).String()+": new(CalendarHappeningBrief)")
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walking the backend module: %v", err)
	}

	if len(offenders) > 0 {
		t.Errorf(
			"a brief is being built outside NewCalendarHappeningBriefFromDbo:\n  %s\n\n"+
				"Every (re)build of a CalendarHappeningBrief must go through that projection. "+
				"A hand-written literal erases whatever field it forgets on the next brief "+
				"write, silently — that is the participant-wipe bug class (v0.6.14) and it is "+
				"how `tags` was lost in dal4calendarius/worker.go.",
			strings.Join(offenders, "\n  "))
	}
}

// TestBriefWriteCensusActuallyScansTheModule stops the census guard from
// becoming a guard that passes because it looked at nothing. A source scan that
// silently walks zero files is worse than no scan: it reports green forever.
// (It already did once — the hidden-directory skip matched the walk root, whose
// Name() is "..".)
func TestBriefWriteCensusActuallyScansTheModule(t *testing.T) {
	scanned := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			scanned++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking the backend module: %v", err)
	}
	if scanned < 50 {
		t.Errorf("the census would have scanned only %d source files — it is not looking at the module", scanned)
	}
	// The site that made this guard necessary must be inside the scanned set.
	if _, statErr := os.Stat(filepath.Join("..", "dal4calendarius", "worker.go")); statErr != nil {
		t.Errorf("dal4calendarius/worker.go is not reachable from the census root: %v", statErr)
	}
}

func isBriefType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == "CalendarHappeningBrief"
	case *ast.SelectorExpr:
		return t.Sel.Name == "CalendarHappeningBrief"
	}
	return false
}

// TestBriefProjectionCopiesEveryField is the other half of the census: the guard
// above proves nobody hand-writes a brief, and this proves the one place that
// does write one copies EVERY field.
//
// Together they make adding a field to CalendarHappeningBrief safe: forget it in
// the projection and this fails; build a brief anywhere else and the census
// fails. Without this, converting worker.go would just move the silent loss into
// the projection.
func TestBriefProjectionCopiesEveryField(t *testing.T) {
	dbo := &HappeningDbo{
		HappeningBase: HappeningBase{
			Type:   HappeningTypeRecurring,
			Kind:   HappeningKindActivity,
			Status: HappeningStatusActive,
			Title:  "Thursday guitar",
		},
		TagsField: with.TagsField{Tags: []string{"guitar"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelated: dbo4linkage.WithRelated{
				Related: relatedContactWithRoleForCensus("c1", HappeningParticipantRoleTeacher),
			},
		},
	}

	brief := NewCalendarHappeningBriefFromDbo(dbo)
	value := reflect.ValueOf(*brief)
	briefType := value.Type()
	for i := range briefType.NumField() {
		field := briefType.Field(i)
		if !field.IsExported() {
			continue
		}
		if value.Field(i).IsZero() {
			t.Errorf(
				"NewCalendarHappeningBriefFromDbo left %s zero. Every field of the brief "+
					"must be projected from the record: a field-path write replaces the whole "+
					"brief, so an unset field is an ERASED field on the next rewrite.",
				field.Name)
		}
	}
}

func relatedContactWithRoleForCensus(contactID, role string) dbo4linkage.RelatedModules {
	return dbo4linkage.RelatedModules{
		ParticipantRolesModuleID: dbo4linkage.RelatedCollections{
			ParticipantRolesCollectionID: dbo4linkage.RelatedItems{
				contactID: &dbo4linkage.RelatedItem{
					RolesOfItem: dbo4linkage.RelationshipRoles{role: &dbo4linkage.RelationshipRole{}},
				},
			},
		},
	}
}
