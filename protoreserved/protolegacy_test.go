//go:build protolegacy

package protoreserved_test

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestLegacyMessageSetDependencyDoesNotBlockUnrelatedScope(t *testing.T) {
	t.Parallel()
	legacy := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("legacy/message_set.proto"),
		Package: proto.String("legacy.v1"),
		Syntax:  proto.String("proto2"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name:    proto.String("MessageSet"),
			Options: &descriptorpb.MessageOptions{MessageSetWireFormat: proto.Bool(true)},
			// MessageSet allows extensions 4 to max (exclusive end here is
			// MaxInt32, not the maximum ordinary protobuf field plus one).
			ExtensionRange: []*descriptorpb.DescriptorProto_ExtensionRange{{
				Start: proto.Int32(4), End: proto.Int32(2147483647),
			}},
		}},
	}
	ordinary := requestFile(&descriptorpb.DescriptorProto{
		Name:  proto.String("Request"),
		Field: []*descriptorpb.FieldDescriptorProto{stringField("published", 1)},
	})
	ordinary.Dependency = []string{"legacy/message_set.proto"}
	current := descriptorSet(t, ordinary, legacy)
	baseline := descriptorSet(t, legacy, ordinary)
	run(t, 0, "--current", current, "--baseline", baseline, "--file", requestPath)

	// Legacy dependency validation must not skip the selected ordinary file.
	premature := proto.Clone(ordinary).(*descriptorpb.FileDescriptorProto)
	premature.MessageType[0].ReservedName = []string{"draft"}
	current = descriptorSet(t, legacy, premature)
	output := run(t, 1, "--current", current, "--baseline", baseline, "--file", requestPath)
	assertDiagnostic(t, output, requestPath, requestName, `\bdraft\b`)
}
