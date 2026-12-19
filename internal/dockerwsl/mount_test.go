package dockerwsl

import (
	"reflect"
	"testing"
)

func TestWindowsBindSources(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`type=bind,source=C:\Тест задачи\run,target=/workspace,readonly`, `type=bind,source=/mnt/c/Тест задачи/run,target=/workspace,readonly`},
		{`target=/workspace,type=bind,src=D:/work/run`, `target=/workspace,type=bind,src=/mnt/d/work/run`},
		{`type=volume,source=cache,target=/cache`, `type=volume,source=cache,target=/cache`},
	} {
		got, err := TranslateArgs([]string{"container", "create", "--mount", tc.in, "image"})
		if err != nil || got[3] != tc.want {
			t.Fatalf("%q: %v, %v", tc.in, got, err)
		}
		got, err = TranslateArgs([]string{"container", "create", "--mount=" + tc.in, "image"})
		if err != nil || got[2] != "--mount="+tc.want {
			t.Fatalf("equals syntax: %v, %v", got, err)
		}
	}
}

func TestAmbiguousSourcesFailClosed(t *testing.T) {
	for _, source := range []string{`C:relative`, `\\host\share`, `/tmp/work`, `C:\..\private`, `C:\x\..\private`, `1:\work`, "C:\\bad\x00path"} {
		if _, err := TranslateArgs([]string{"container", "create", "--mount", "type=bind,source=" + source + ",target=/w"}); err == nil {
			t.Fatalf("accepted %q", source)
		}
	}
	for _, mount := range []string{"type=bind,target=/w", `type=bind,src=C:\a,source=C:\b,target=/w`} {
		if _, err := TranslateArgs([]string{"container", "create", "--mount", mount}); err == nil {
			t.Fatalf("accepted %q", mount)
		}
	}
	if _, err := TranslateArgs([]string{"container", "create", "--mount"}); err == nil {
		t.Fatal("accepted missing mount")
	}
}

func TestImageArgumentsRemainData(t *testing.T) {
	in := []string{"container", "create", "--entrypoint", "echo", "image", "--mount", `type=bind,source=C:\secret,target=/w`}
	got, err := TranslateArgs(in)
	if err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("changed image argv: %v, %v", got, err)
	}
}

func TestArgumentsRemainData(t *testing.T) {
	in := []string{"exec", "container", "--", "echo", `type=bind,source=C:\private,target=/w`, "--mount", `type=bind,source=C:\private,target=/w`}
	before := append([]string(nil), in...)
	got, err := TranslateArgs(in)
	if err != nil || !reflect.DeepEqual(got, before) || !reflect.DeepEqual(in, before) {
		t.Fatalf("changed literal command: %v, %v", got, err)
	}
}
