package protoreserved_test

import (
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestMissingOrAmbiguousScopeAndHistoryEvidence(t *testing.T) {
	t.Parallel()
	current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
	missing := filepath.Join(t.TempDir(), "absent.binpb")
	base := []string{"--current", current, "--baseline", baseline}
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "missing current",
			args: []string{"--baseline", baseline, "--file", requestPath},
		},
		{
			name: "missing baseline evidence",
			args: []string{"--current", current, "--file", requestPath},
		},
		{
			name: "history alone is not an active baseline",
			args: []string{"--current", current, "--history", baseline, "--file", requestPath},
		},
		{
			name: "active baseline and no history mutually exclusive",
			args: []string{"--current", current, "--baseline", baseline, "--no-production-history", "--file", requestPath},
		},
		{
			name: "history and no history mutually exclusive",
			args: []string{"--current", current, "--history", baseline, "--no-production-history", "--file", requestPath},
		},
		{
			name: "missing scope",
			args: base,
		},
		{
			name: "duplicate exact scope",
			args: []string{"--current", current, "--baseline", baseline, "--file", requestPath, "--file", requestPath},
		},
		{
			name: "unrecognized scoped file",
			args: []string{"--current", current, "--baseline", baseline, "--file", "unrecognized.proto"},
		},
		{
			name: "basename is not an exact scoped descriptor path",
			args: []string{"--current", current, "--baseline", baseline, "--file", "request.proto"},
		},
		{
			name: "known and unknown scoped files",
			args: []string{"--current", current, "--baseline", baseline, "--file", requestPath, "--file", "unrecognized.proto"},
		},
		{
			name: "missing current descriptor file",
			args: []string{"--current", missing, "--baseline", baseline, "--file", requestPath},
		},
		{
			name: "missing active baseline descriptor file",
			args: []string{"--current", current, "--baseline", missing, "--file", requestPath},
		},
		{
			name: "missing historical descriptor file",
			args: []string{"--current", current, "--baseline", baseline, "--history", missing, "--file", requestPath},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run(t, 2, tt.args...)
		})
	}
}

func TestInvalidDescriptorEvidenceCannotPass(t *testing.T) {
	t.Parallel()
	current := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
	baseline := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}))
	// Edition 2024 option imports are present in option_dependency, not
	// ordinary dependency. The imported file defines an actual custom option.
	const optionPath = "options/metadata.proto"
	optionSchema := &descriptorpb.FileDescriptorProto{
		Name:       proto.String(optionPath),
		Package:    proto.String("options.v1"),
		Syntax:     proto.String("proto2"),
		Dependency: []string{"google/protobuf/descriptor.proto"},
		Extension: []*descriptorpb.FieldDescriptorProto{{
			Name:     proto.String("classification"),
			Number:   proto.Int32(50001),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			Extendee: proto.String(".google.protobuf.MessageOptions"),
		}},
	}
	editionRequest := &descriptorpb.FileDescriptorProto{
		Name:             proto.String(requestPath),
		Package:          proto.String("api.v1"),
		Syntax:           proto.String("editions"),
		Edition:          descriptorpb.Edition_EDITION_2024.Enum(),
		OptionDependency: []string{optionPath},
		MessageType:      []*descriptorpb.DescriptorProto{{Name: proto.String("Request")}},
	}
	descriptorSchema := protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto)
	invalidProductionField := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("impossible_field", 19500)},
	}))
	invalid := []struct {
		name string
		path string
	}{
		{
			name: "missing edition 2024 option dependency",
			path: descriptorSet(t, editionRequest, descriptorSchema),
		},
		{
			name: "ordinary field in implementation-reserved number block",
			path: invalidProductionField,
		},
		{name: "malformed wire data", path: descriptorBytes(t, []byte{0xff})},
		{name: "empty descriptor set", path: descriptorSet(t)},
		{name: "nonempty bytes with no descriptor files", path: descriptorBytes(t, []byte{0x10, 0x01})},
		{
			name: "duplicate file paths",
			path: descriptorSet(t,
				requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}),
				protoFile(requestPath, "other.v1", &descriptorpb.DescriptorProto{Name: proto.String("Response")}),
			),
		},
		{
			name: "duplicate messages in one file",
			path: descriptorSet(t, protoFile(requestPath, "api.v1",
				&descriptorpb.DescriptorProto{Name: proto.String("Request")},
				&descriptorpb.DescriptorProto{Name: proto.String("Request")},
			)),
		},
		{
			name: "duplicate message identity across files",
			path: descriptorSet(t,
				requestFile(&descriptorpb.DescriptorProto{Name: proto.String("Request")}),
				protoFile("api/v1/alias.proto", "api.v1", &descriptorpb.DescriptorProto{Name: proto.String("Request")}),
			),
		},
		{
			name: "empty reservation range",
			path: descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
				Name:          proto.String("Request"),
				ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(11, 11)},
			})),
		},
		{
			name: "reversed reservation range",
			path: descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
				Name:          proto.String("Request"),
				ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(14, 13)},
			})),
		},
		{
			name: "reservation beyond maximum field number",
			path: descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
				Name:          proto.String("Request"),
				ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(536870911, 536870913)},
			})),
		},
		{
			name: "zero reservation start",
			path: descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
				Name:          proto.String("Request"),
				ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(0, 3)},
			})),
		},
		{
			name: "unlinked import",
			path: descriptorSet(t, &descriptorpb.FileDescriptorProto{
				Name:        proto.String(requestPath),
				Package:     proto.String("api.v1"),
				Syntax:      proto.String("proto3"),
				Dependency:  []string{"missing/import.proto"},
				MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Request")}},
			}),
		},
	}
	t.Run("complete edition 2024 option dependency is valid", func(t *testing.T) {
		t.Parallel()
		complete := descriptorSet(t, editionRequest, optionSchema, descriptorSchema)
		completeBaseline := descriptorSet(t, editionRequest, descriptorSchema, optionSchema)
		completeHistory := descriptorSet(t, optionSchema, editionRequest, descriptorSchema)
		run(t, 0, "--current", complete, "--baseline", completeBaseline, "--history", completeHistory, "--file", requestPath)
	})
	t.Run("invalid alleged production declaration cannot authorize reservation", func(t *testing.T) {
		t.Parallel()
		claim := descriptorSet(t, requestFile(&descriptorpb.DescriptorProto{
			Name:          proto.String("Request"),
			ReservedName:  []string{"impossible_field"},
			ReservedRange: []*descriptorpb.DescriptorProto_ReservedRange{reservedRange(19500, 19501)},
		}))
		run(t, 2, "--current", claim, "--baseline", invalidProductionField, "--file", requestPath)
		run(t, 2, "--current", claim, "--baseline", baseline, "--history", invalidProductionField, "--file", requestPath)
	})
	for _, fixture := range invalid {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			t.Run("current", func(t *testing.T) {
				t.Parallel()
				run(t, 2, "--current", fixture.path, "--baseline", baseline, "--file", requestPath)
			})
			t.Run("second active baseline", func(t *testing.T) {
				t.Parallel()
				run(t, 2, "--current", current, "--baseline", baseline, "--baseline", fixture.path, "--file", requestPath)
			})
			t.Run("history", func(t *testing.T) {
				t.Parallel()
				run(t, 2, "--current", current, "--baseline", baseline, "--history", fixture.path, "--file", requestPath)
			})
		})
	}
}
