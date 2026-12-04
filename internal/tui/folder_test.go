package tui

import (
	"strings"
	"testing"
)

// covers the scan form turning a report into a screen
func TestScanFormShowsReport(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{
		Rows:   [][2]string{{"Sodium", "client · ok"}, {"Lithium", "both · ok"}},
		Footer: "no blockers for 2 mods",
	}}
	form := newScanForm(f.backend().Folder).(*form)
	form.fields[indexOf(t, form.fields, "folder")].input.SetValue("~/mods")
	form.fields[indexOf(t, form.fields, "version")].input.SetValue("26.3")

	done := find[formDoneMsg](t, drain(t, form.apply()))
	if done.err != nil {
		t.Fatalf("scan: %v", done.err)
	}
	if done.next == nil {
		t.Fatal("the scan produced no report screen")
	}

	view := done.next.View(100, 40)
	for _, want := range []string{"Sodium", "client · ok", "no blockers"} {
		if !strings.Contains(view, want) {
			t.Errorf("report missing %q:\n%s", want, view)
		}
	}
}

// covers the form staying open under the report so the path can be changed
func TestScanFormKeepsFormUnderReport(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{Rows: [][2]string{{"Sodium", "client · ok"}}}}
	form := newScanForm(f.backend().Folder).(*form)
	done := find[formDoneMsg](t, drain(t, form.apply()))

	next, cmd := form.Update(done)
	if next != form {
		t.Fatal("the form closed instead of staying under the report")
	}
	if cmd == nil {
		t.Fatal("no command pushed the report")
	}
}

// covers the pack form opening a review instead of writing at once
func TestPackFormOpensReview(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{Total: 5, Unknown: 2}}
	form := newPackForm(f.backend().Folder).(*form)
	form.fields[indexOf(t, form.fields, "folder")].input.SetValue("/mods")
	form.fields[indexOf(t, form.fields, "version")].input.SetValue("26.3")
	form.fields[indexOf(t, form.fields, "loader")].input.SetValue("0.20.1")
	form.fields[indexOf(t, form.fields, "include")].current = 1 // server
	form.fields[indexOf(t, form.fields, "format")].current = 1  // mrpack
	form.fields[indexOf(t, form.fields, "out")].input.SetValue("/packs")
	form.fields[indexOf(t, form.fields, "name")].input.SetValue("amigos")

	done := find[formDoneMsg](t, drain(t, form.apply()))
	if done.err != nil {
		t.Fatalf("pack: %v", done.err)
	}
	review, ok := done.next.(*packReview)
	if !ok {
		t.Fatalf("next = %T, want the pack review", done.next)
	}

	view := review.View(100, 40)
	for _, want := range []string{"/mods", "26.3", "mrpack", "2 without a side"} {
		if !strings.Contains(view, want) {
			t.Errorf("review missing %q:\n%s", want, view)
		}
	}
	for _, want := range []string{"include them:", "no, they stay out"} {
		if !strings.Contains(view, want) {
			t.Errorf("the unclassified question is missing %q:\n%s", want, view)
		}
	}
}

// covers the review writing with the answer about the unclassified mods
func TestPackReviewWrites(t *testing.T) {
	t.Parallel()

	f := &fake{packPath: "/packs/amigos.mrpack"}
	review := newPackReview(f.backend().Folder, PackSettings{
		Folder: "/mods", Game: "26.3", Loader: "0.20.1",
		Format: "mrpack", Include: "server", Out: "/packs", Name: "amigos",
	}, FolderReport{Total: 5, Unknown: 2})

	if _, cmd := review.Update(press("u")); cmd != nil {
		t.Fatal("toggling asked for work")
	}
	if !review.keep {
		t.Fatal("the toggle did not turn on")
	}

	_, cmd := review.Update(press("enter"))
	msgs := drain(t, cmd)
	done := find[packWrittenMsg](t, msgs)
	if done.err != nil {
		t.Fatalf("write: %v", done.err)
	}
	if done.outcome.Path != "/packs/amigos.mrpack" {
		t.Errorf("path = %q", done.outcome.Path)
	}
	if !f.keepUnknown {
		t.Error("the review did not pass the answer to the writer")
	}
	if f.packArgs.Include != "server" {
		t.Errorf("include = %q", f.packArgs.Include)
	}
}

// covers the question staying out of a pack that carries everything
func TestPackReviewHidesToggleForAll(t *testing.T) {
	t.Parallel()

	review := newPackReview(FolderBackend{}, PackSettings{Include: "all"}, FolderReport{Unknown: 2})
	if strings.Contains(review.View(100, 40), "include them") {
		t.Errorf("the toggle is offered for an all-mods pack:\n%s", review.View(100, 40))
	}
}

// covers the scan form sending the offline choice
func TestScanFormOffline(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{Rows: [][2]string{{"Sodium", "client · ok"}}}}
	form := newScanForm(f.backend().Folder).(*form)
	form.fields[indexOf(t, form.fields, "folder")].input.SetValue("/mods")
	form.fields[indexOf(t, form.fields, "modrinth")].current = 1 // offline

	done := find[formDoneMsg](t, drain(t, form.apply()))
	if done.err != nil {
		t.Fatalf("scan: %v", done.err)
	}
	if !f.scanArgs.Offline {
		t.Error("the offline answer did not reach the backend")
	}
}

// covers the scan report carrying the sections the command prints
func TestScanReportShowsNotes(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{
		Rows:  [][2]string{{"Sodium", "client · ok"}},
		Notes: []string{"MISSING DEPENDENCIES", "  sodium needs fabric-api"},
	}}
	form := newScanForm(f.backend().Folder).(*form)
	form.fields[indexOf(t, form.fields, "folder")].input.SetValue("/mods")

	done := find[formDoneMsg](t, drain(t, form.apply()))
	view := done.next.View(100, 40)
	if !strings.Contains(view, "MISSING DEPENDENCIES") || !strings.Contains(view, "fabric-api") {
		t.Errorf("the report lost the missing dependencies:\n%s", view)
	}
}

// covers Fabric being offered as a build in the create form
func TestCreateFormOffersFabric(t *testing.T) {
	t.Parallel()

	f := minecraftFake()
	form := newCreateForm(t.Context(), f.backend()).(*form)
	build := form.fields[indexOf(t, form.fields, "mc-publisher")]
	found := false
	for _, option := range build.choices {
		if option.value == "fabric" {
			found = true
		}
	}
	if !found {
		t.Fatalf("build choices = %v, want fabric", build.choices)
	}
}

// covers the pack form naming the loader instead of letting the pack guess it
func TestPackFormNamesTheLoader(t *testing.T) {
	t.Parallel()

	f := &fake{folderRows: FolderReport{Total: 1}}
	form := newPackForm(f.backend().Folder).(*form)
	form.fields[indexOf(t, form.fields, "folder")].input.SetValue("/mods")
	form.fields[indexOf(t, form.fields, "version")].input.SetValue("26.3")
	form.fields[indexOf(t, form.fields, "publisher")].current = 3 // forge
	form.fields[indexOf(t, form.fields, "loader")].input.SetValue("66.1.9")

	done := find[formDoneMsg](t, drain(t, form.apply()))
	if done.err != nil {
		t.Fatalf("pack: %v", done.err)
	}
	review, ok := done.next.(*packReview)
	if !ok {
		t.Fatalf("next = %T, want the pack review", done.next)
	}
	if review.settings.Publisher != "forge" {
		t.Errorf("publisher = %q, want forge", review.settings.Publisher)
	}
	if f.scanArgs.Publisher != "forge" {
		t.Errorf("scan publisher = %q, want forge", f.scanArgs.Publisher)
	}
	if view := review.View(100, 40); !strings.Contains(view, "forge") {
		t.Errorf("review does not name the loader:\n%s", view)
	}
}
