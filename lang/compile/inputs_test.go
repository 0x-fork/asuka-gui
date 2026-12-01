package compile

import (
	"strings"
	"testing"
)

// asuka-run -inputs (core/runner/inputs.c) says what each test reads that
// isn't code, as it reads it: a file, a directory, an environment
// variable, the environment; run here under the sanitizers.
func TestRunnerInputs(t *testing.T) {
	runner := testRunner(t)
	src := `import platform/fs
import platform/os

test "reads" {
  let text = try fs.readText("testdata/programs/hello.asuka")
  let names = try fs.readDir("testdata/programs")
  let home = os.env("ASUKA_INPUTS_PROBE")
  let all = os.environ()
  let gone = fs.exists("testdata/no-such-file")
  let entries = try? fs.listArchive("testdata/no-such.zip")
  expect(text.count() > 0 && names.count() > 0 && home == none && all.count() >= 0 && !gone && entries == none)
}

test "reads nothing" {
  expect(1 + 1 == 2)
}
`
	res := Files(map[string][]byte{"inputs_test.asuka": []byte(src)}, nil)
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	out, err := Run(runner, res.Module, true, "", "-inputs")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		`{"input":"file","path":"testdata/programs/hello.asuka"}`,
		`{"input":"file","path":"testdata/programs"}`,
		`{"input":"env","name":"ASUKA_INPUTS_PROBE"}`,
		`{"input":"environ"}`,
		`{"input":"file","path":"testdata/no-such-file"}`,
		`{"input":"file","path":"testdata/no-such.zip"}`,
		"ok reads\n",
		"ok reads nothing\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	// What the second test said is its own: nothing after the first's
	// result.
	if after := out[strings.Index(out, "ok reads\n"):]; strings.Contains(after, `"input"`) {
		t.Errorf("reads nothing read something:\n%s", after)
	}
}
