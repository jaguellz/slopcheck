package protoreserved_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jaguellz/slopcheck/protoreserved"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

const (
	requestPath = "api/v1/request.proto"
	requestName = "api.v1.Request"
)

func TestNewReservationsMustHaveProductionEvidence(t *testing.T) {
	t.Parallel()
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("published", 1)},
	}))
	tests := []struct {
		name          string
		reservedNames []string
		reservedRange []*descriptorpb.DescriptorProto_ReservedRange
		want          int
		namePattern   string
		numberPattern string
	}{
		{
			name: "unpublished name only", reservedNames: []string{"draft_name"},
			want: 1, namePattern: `\bdraft_name\b`,
		},
		{
			name: "unpublished number only", reservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(42, 43)},
			want: 1, numberPattern: `\b42\b`,
		},
		{
			name: "both unpublished", reservedNames: []string{"draft_name"},
			reservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(42, 43)},
			want:          1, namePattern: `\bdraft_name\b`, numberPattern: `\b42\b`,
		},
		{
			name: "branch rewrite without reservations", want: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
				Name:          proto.String("Request"),
				Field:         []*descriptorpb.FieldDescriptorProto{stringField("published", 1), stringField("revised_draft", 2)},
				ReservedName:  tt.reservedNames,
				ReservedRange: tt.reservedRange,
			}))
			output := run(t, tt.want, "--current", current, "--baseline", baseline, "--file", requestPath)
			if tt.namePattern != "" {
				assertDiagnostic(t, output, requestPath, requestName, tt.namePattern)
			}
			if tt.numberPattern != "" {
				assertDiagnostic(t, output, requestPath, requestName, tt.numberPattern)
			}
		})
	}
}

func TestProductionReservationsAndPublishedFieldsRemainAllowed(t *testing.T) {
	t.Parallel()
	// Each active release contributes its actual fields AND existing reservations.
	// The historical release contributes actual fields, although they no longer
	// exist in either active release.
	activeA := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		Field:         []*descriptorpb.FieldDescriptorProto{stringField("active_a", 2)},
		ReservedName:  []string{"reserved_a"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(3, 4)},
	}))
	activeB := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		Field:         []*descriptorpb.FieldDescriptorProto{stringField("active_b", 5)},
		ReservedName:  []string{"reserved_b"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(6, 7)},
	}))
	historical := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("older_published", 9)},
	}))
	current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:         proto.String("Request"),
		ReservedName: []string{"reserved_a", "active_b", "older_published", "active_a", "reserved_b"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{
			reservedRange(2, 4), reservedRange(5, 7), reservedRange(9, 10),
		},
	}))
	run(t, 0, "--current", current, "--baseline", activeA, "--baseline", activeB, "--history", historical, "--file", requestPath)

	t.Run("message reservation may span implementation-reserved field-number block", func(t *testing.T) {
		t.Parallel()
		// Unlike declared fields, a .proto reservation range can include the
		// implementation-reserved interval [19000, 20000).
		baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name:          proto.String("Request"),
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(18999, 20002)},
		}))
		current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name:          proto.String("Request"),
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(18999, 20002)},
		}))
		run(t, 0, "--current", current, "--baseline", baseline, "--file", requestPath)
	})
}

func TestHistoricalReservationsAloneAreNotPublicationEvidence(t *testing.T) {
	t.Parallel()
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name: proto.String("Request"),
	}))
	historical := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		ReservedName:  []string{"historic_reservation"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(12, 13)},
	}))
	current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		ReservedName:  []string{"historic_reservation"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(12, 13)},
	}))
	output := run(t, 1, "--current", current, "--baseline", baseline, "--history", historical, "--file", requestPath)
	assertDiagnostic(t, output, requestPath, requestName, `\bhistoric_reservation\b`)
	assertDiagnostic(t, output, requestPath, requestName, `\b12\b`)
}

func TestRangesSubtractAllowedIntervalsWithoutEnumeratingNumbers(t *testing.T) {
	t.Parallel()
	// Protobuf message reservation ends are exclusive. This range includes
	// almost the entire legal field-number domain; only three gaps remain.
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		Field:         []*descriptorpb.FieldDescriptorProto{stringField("first", 1), stringField("third", 3)},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(100, 536870909)},
	}))
	historical := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("last", 536870911)},
	}))
	current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(1, 536870912)},
	}))
	output := run(t, 1, "--current", current, "--baseline", baseline, "--history", historical, "--file", requestPath)
	assertDiagnostic(t, output, requestPath, requestName, `\b2\b`)
	assertDiagnostic(t, output, requestPath, requestName, `\b4\b[^\n]*\b99\b`)
	assertDiagnostic(t, output, requestPath, requestName, `\b536870909\b[^\n]*\b536870910\b`)
	if len(output) > 2048 {
		t.Errorf("Run(large range) emitted %d bytes, want compact interval diagnostics", len(output))
	}
	// The allowed edges must not be included in the reported numeric gaps.
	for _, allowed := range []string{"1", "3", "100", "536870908", "536870911", "536870912"} {
		pattern := regexp.MustCompile(`\b` + allowed + `\b`)
		for _, line := range strings.Split(output, "\n") {
			if strings.Contains(line, requestPath) && strings.Contains(line, requestName) && pattern.MatchString(line) {
				t.Errorf("Run(large range) reports allowed number or exclusive end %s in %q", allowed, line)
			}
		}
	}
}

func TestReservationScopeUsesQualifiedMessageAndExactFileIdentity(t *testing.T) {
	t.Parallel()
	const (
		movedPath  = "new/requests.proto"
		otherPath  = "other/requests.proto"
		importPath = "imports/requests.proto"
	)
	baseline := descriptorSet(t, protoFile("old/requests.proto", "api.v1", &descriptorpb.DescriptorProto{
		Name: proto.String("Outer"),
		NestedType: []*descriptorpb.DescriptorProto{{
			Name:  proto.String("Record"),
			Field: []*descriptorpb.FieldDescriptorProto{stringField("used_in_outer", 9)},
		}},
	}))
	reservedRecord := func() *descriptorpb.DescriptorProto {
		return &descriptorpb.DescriptorProto{
			Name:          proto.String("Record"),
			ReservedName:  []string{"used_in_outer"},
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(9, 10)},
		}
	}
	moved := protoFile(movedPath, "api.v1", &descriptorpb.DescriptorProto{
		Name:       proto.String("Outer"),
		NestedType: []*descriptorpb.DescriptorProto{reservedRecord()},
	})
	moved.Dependency = []string{importPath}
	moved.MessageType[0].Field = []*descriptorpb.FieldDescriptorProto{{
		Name:     proto.String("imported"),
		Number:   proto.Int32(1),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
		TypeName: proto.String(".imports.v1.Record"),
	}}
	other := protoFile(otherPath, "foreign.v1", &descriptorpb.DescriptorProto{
		Name:       proto.String("Outer"),
		NestedType: []*descriptorpb.DescriptorProto{reservedRecord()},
	})
	imported := protoFile(importPath, "imports.v1", reservedRecord())
	current := descriptorSet(t, moved, other, imported)

	t.Run("moved_message_allowed_and_imports_not_scanned", func(t *testing.T) {
		t.Parallel()
		run(t, 0, "--current", current, "--baseline", baseline, "--file", movedPath)
	})
	t.Run("different_package_not_conflated", func(t *testing.T) {
		t.Parallel()
		output := run(t, 1, "--current", current, "--baseline", baseline, "--file", movedPath, "--file", otherPath)
		assertDiagnostic(t, output, otherPath, "foreign.v1.Outer.Record", `\bused_in_outer\b`)
		assertDiagnostic(t, output, otherPath, "foreign.v1.Outer.Record", `\b9\b`)
		if strings.Contains(output, "api.v1.Outer.Record") || strings.Contains(output, "imports.v1.Record") {
			t.Errorf("Run(selected moved and foreign files) reported unviolated or out-of-scope messages: %q", output)
		}
	})
	t.Run("same_package_different_parent_not_conflated", func(t *testing.T) {
		t.Parallel()
		withOtherParent := proto.Clone(moved).(*descriptorpb.FileDescriptorProto)
		withOtherParent.MessageType = append(withOtherParent.MessageType, &descriptorpb.DescriptorProto{
			Name:       proto.String("AnotherOuter"),
			NestedType: []*descriptorpb.DescriptorProto{reservedRecord()},
		})
		current := descriptorSet(t, withOtherParent, imported)
		output := run(t, 1, "--current", current, "--baseline", baseline, "--file", movedPath)
		assertDiagnostic(t, output, movedPath, "api.v1.AnotherOuter.Record", `\bused_in_outer\b`)
		assertDiagnostic(t, output, movedPath, "api.v1.AnotherOuter.Record", `\b9\b`)
		if strings.Contains(output, "api.v1.Outer.Record") {
			t.Errorf("Run(selected moved file) reported already-published identity: %q", output)
		}
	})
	t.Run("synthetic map entry fields are not a published declaration", func(t *testing.T) {
		t.Parallel()
		mapBaseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name: proto.String("Request"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name:     proto.String("labels"),
				Number:   proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: proto.String(".api.v1.Request.LabelsEntry"),
			}},
			NestedType: []*descriptorpb.DescriptorProto{{
				Name:    proto.String("LabelsEntry"),
				Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
				Field:   []*descriptorpb.FieldDescriptorProto{stringField("key", 1), stringField("value", 2)},
			}},
		}))
		// Reserving the actual map declaration on the owning message is legal.
		parentReservation := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name:          proto.String("Request"),
			ReservedName:  []string{"labels"},
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(1, 2)},
		}))
		run(t, 0, "--current", parentReservation, "--baseline", mapBaseline, "--file", requestPath)

		// Replacing the synthesized map entry with an explicitly declared
		// nested message at its old qualified name cannot publish key or 1.
		explicitNested := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name:          proto.String("Request"),
			ReservedName:  []string{"labels"},
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(1, 2)},
			NestedType: []*descriptorpb.DescriptorProto{{
				Name:          proto.String("LabelsEntry"),
				ReservedName:  []string{"key"},
				ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(1, 2)},
			}},
		}))
		const entryName = "api.v1.Request.LabelsEntry"
		output := run(t, 1, "--current", explicitNested, "--baseline", mapBaseline, "--file", requestPath)
		assertDiagnostic(t, output, requestPath, entryName, `\bkey\b`)
		assertDiagnostic(t, output, requestPath, entryName, `\b1\b`)
		for _, line := range strings.Split(output, "\n") {
			if strings.Contains(line, requestPath) && strings.Contains(line, requestName) && !strings.Contains(line, entryName) {
				t.Errorf("Run(explicit nested message) also reported the published parent map field: %q", line)
			}
		}

		// Inactive releases provide actual field declarations as evidence, but
		// their synthesized map entry fields must still be excluded.
		active := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
		run(t, 0, "--current", parentReservation, "--baseline", active, "--history", mapBaseline, "--file", requestPath)
		output = run(t, 1, "--current", explicitNested, "--baseline", active, "--history", mapBaseline, "--file", requestPath)
		assertDiagnostic(t, output, requestPath, entryName, `\bkey\b`)
		assertDiagnostic(t, output, requestPath, entryName, `\b1\b`)
	})
}

func TestVerifiedNoProductionHistory(t *testing.T) {
	t.Parallel()
	clean := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("draft", 1)},
	}))
	run(t, 0, "--current", clean, "--no-production-history", "--file", requestPath)
	reserved := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:          proto.String("Request"),
		ReservedName:  []string{"draft"},
		ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(7, 8)},
	}))
	output := run(t, 1, "--current", reserved, "--no-production-history", "--file", requestPath)
	assertDiagnostic(t, output, requestPath, requestName, `\bdraft\b`)
	assertDiagnostic(t, output, requestPath, requestName, `\b7\b`)
}

func TestDiagnosticOutputIsDeterministicAndInputsAreReadOnly(t *testing.T) {
	t.Parallel()
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
	current := descriptorSet(t,
		protoFile("z.proto", "zpkg", &descriptorpb.DescriptorProto{Name: proto.String("Z"), ReservedName: []string{"draft_z"}}),
		protoFile("a.proto", "apkg", &descriptorpb.DescriptorProto{Name: proto.String("A"), ReservedName: []string{"draft_a"}}),
	)
	before := map[string][]byte{current: readBytes(t, current), baseline: readBytes(t, baseline)}
	args := []string{"--current", current, "--baseline", baseline, "--file", "z.proto", "--file", "a.proto"}
	first := run(t, 1, args...)
	assertDiagnostic(t, first, "z.proto", "zpkg.Z", `\bdraft_z\b`)
	assertDiagnostic(t, first, "a.proto", "apkg.A", `\bdraft_a\b`)
	if second := run(t, 1, args...); first != second {
		t.Errorf("Run(same arguments) diagnostics = %q, want %q", second, first)
	}
	for path, original := range before {
		if actual := readBytes(t, path); !bytes.Equal(original, actual) {
			t.Errorf("Run(reservation violations) changed descriptor input %q; want original bytes", path)
		}
		if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
			t.Errorf("Run(reservation violations) input directory entries = %v, %v; want only original descriptor", entries, err)
		}
	}
}

func run(t *testing.T, want int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if got := protoreserved.Run(args, &stdout, &stderr); got != want {
		t.Fatalf("Run(%q) = %d, want %d; stdout=%q stderr=%q", args, got, want, stdout.String(), stderr.String())
	}
	return stdout.String() + "\n" + stderr.String()
}

func assertDiagnostic(t *testing.T, output, path, message, subjectPattern string) {
	t.Helper()
	subject := regexp.MustCompile(subjectPattern)
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, path) && strings.Contains(line, message) && subject.MatchString(line) {
			return
		}
	}
	t.Errorf("Run diagnostics = %q, want file %q, message %q and subject matching %q on one diagnostic", output, path, message, subjectPattern)
}

func descriptorSet(t *testing.T, files ...*descriptorpb.FileDescriptorProto) string {
	t.Helper()
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: files})
	if err != nil {
		t.Fatalf("proto.Marshal fixture: %v", err)
	}
	return descriptorBytes(t, data)
}

func descriptorBytes(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "descriptor.binpb")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q): %v", path, err)
	}
	return path
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	return data
}

func requestFile(message *descriptorpb.DescriptorProto) *descriptorpb.FileDescriptorProto {
	return protoFile(requestPath, "api.v1", message)
}

func protoFile(path, pkg string, messages ...*descriptorpb.DescriptorProto) *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:        proto.String(path),
		Package:     proto.String(pkg),
		Syntax:      proto.String("proto3"),
		MessageType: messages,
	}
}

func stringField(name string, number int32) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{
		Name:   proto.String(name),
		Number: proto.Int32(number),
		Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
	}
}

func reservedRange(start, end int32) *descriptorpb.DescriptorProto_ReservedRange {
	return &descriptorpb.DescriptorProto_ReservedRange{Start: proto.Int32(start), End: proto.Int32(end)}
}
