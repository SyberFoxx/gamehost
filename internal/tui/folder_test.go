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

// covers the pack form sending every answer to the backend
func TestPackFormSendsSettings(t *testing.T) {
	t.Parallel()

	f := &fake{packPath: "/tmp/amigos.zip"}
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
	if !strings.Contains(done.note, "amigos.zip") {
		t.Errorf("note = %q", done.note)
	}
	want := PackSettings{
		Folder: "/mods", Game: "26.3", Loader: "0.20.1",
		Format: "mrpack", Include: "server", Out: "/packs", Name: "amigos",
	}
	if f.packArgs != want {
		t.Errorf("settings = %+v, want %+v", f.packArgs, want)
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
