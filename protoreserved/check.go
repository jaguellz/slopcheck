package protoreserved

import (
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

type productionSet struct {
	files    *protoregistry.Files
	isActive bool
}

func check(opts options) ([]string, error) {
	current, err := loadDescriptorSet(opts.current)
	if err != nil {
		return nil, err
	}
	selected := make([]protoreflect.FileDescriptor, 0, len(opts.files))
	for _, name := range opts.files {
		file, err := current.FindFileByPath(name)
		if err != nil {
			return nil, fmt.Errorf("current descriptor file %q: %w", name, err)
		}
		selected = append(selected, file)
	}

	production := make([]productionSet, 0, len(opts.baselines)+len(opts.history))
	for i, input := range slices.Concat(opts.baselines, opts.history) {
		files, err := loadDescriptorSet(input)
		if err != nil {
			return nil, err
		}
		production = append(production, productionSet{files: files, isActive: i < len(opts.baselines)})
	}

	var findings []string
	for _, file := range selected {
		findings = checkMessages(file.Messages(), production, findings)
	}
	slices.Sort(findings)
	return findings, nil
}

func loadDescriptorSet(input string) (*protoregistry.Files, error) {
	data, err := os.ReadFile(input)
	if err != nil {
		return nil, fmt.Errorf("read descriptor set %q: %w", input, err)
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("decode descriptor set %q: %w", input, err)
	}
	if len(set.GetFile()) == 0 {
		return nil, fmt.Errorf("empty descriptor set %q", input)
	}
	fileNames := make(map[string]struct{}, len(set.GetFile()))
	for _, file := range set.GetFile() {
		name := file.GetName()
		if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\\x00\r\n") {
			return nil, fmt.Errorf("descriptor set %q has invalid file name %q", input, name)
		}
		fileNames[name] = struct{}{}
		if err := validateMessages(file.GetMessageType()); err != nil {
			return nil, fmt.Errorf("descriptor set %q file %q: %w", input, name, err)
		}
	}
	for _, file := range set.GetFile() {
		for _, dependency := range file.GetOptionDependency() {
			if _, ok := fileNames[dependency]; !ok {
				return nil, fmt.Errorf("descriptor set %q file %q has missing option dependency %q", input, file.GetName(), dependency)
			}
		}
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		return nil, fmt.Errorf("invalid descriptor set %q: %w", input, err)
	}
	return files, nil
}

func validateMessages(messages []*descriptorpb.DescriptorProto) error {
	for _, message := range messages {
		for _, name := range message.GetReservedName() {
			if !protoreflect.Name(name).IsValid() {
				return fmt.Errorf("message %q has invalid reserved name %q", message.GetName(), name)
			}
		}
		for _, field := range message.GetField() {
			number := protowire.Number(field.GetNumber())
			if protowire.FirstReservedNumber <= number && number <= protowire.LastReservedNumber {
				return fmt.Errorf("message %q field %q uses implementation-reserved number %d", message.GetName(), field.GetName(), number)
			}
		}
		if err := validateMessages(message.GetNestedType()); err != nil {
			return fmt.Errorf("message %q: %w", message.GetName(), err)
		}
	}
	return nil
}

func checkMessages(messages protoreflect.MessageDescriptors, production []productionSet, findings []string) []string {
	for i := 0; i < messages.Len(); i++ {
		message := messages.Get(i)
		if message.ReservedNames().Len() > 0 || message.ReservedRanges().Len() > 0 {
			findings = checkMessage(message, production, findings)
		}
		findings = checkMessages(message.Messages(), production, findings)
	}
	return findings
}

func checkMessage(message protoreflect.MessageDescriptor, production []productionSet, findings []string) []string {
	allowedNames := make(map[protoreflect.Name]struct{})
	var allowedRanges []interval
	for _, release := range production {
		desc, err := release.files.FindDescriptorByName(message.FullName())
		if errors.Is(err, protoregistry.NotFound) {
			continue
		}
		published, ok := desc.(protoreflect.MessageDescriptor)
		if !ok || published.IsMapEntry() {
			continue
		}
		fields := published.Fields()
		for i := 0; i < fields.Len(); i++ {
			field := fields.Get(i)
			allowedNames[field.Name()] = struct{}{}
			allowedRanges = append(allowedRanges, interval{start: field.Number(), end: field.Number() + 1})
		}
		if release.isActive {
			names := published.ReservedNames()
			for i := 0; i < names.Len(); i++ {
				allowedNames[names.Get(i)] = struct{}{}
			}
			ranges := published.ReservedRanges()
			for i := 0; i < ranges.Len(); i++ {
				r := ranges.Get(i)
				allowedRanges = append(allowedRanges, interval{start: r[0], end: r[1]})
			}
		}
	}

	prefix := fmt.Sprintf("%s: %s: premature reserved", message.ParentFile().Path(), message.FullName())
	names := message.ReservedNames()
	for i := 0; i < names.Len(); i++ {
		name := names.Get(i)
		if _, allowed := allowedNames[name]; !allowed {
			findings = append(findings, fmt.Sprintf("%s name %q", prefix, name))
		}
	}
	allowedRanges = mergeIntervals(allowedRanges)
	ranges := message.ReservedRanges()
	for i := 0; i < ranges.Len(); i++ {
		r := ranges.Get(i)
		for _, forbidden := range uncoveredIntervals(interval{start: r[0], end: r[1]}, allowedRanges) {
			if forbidden.start+1 == forbidden.end {
				findings = append(findings, fmt.Sprintf("%s numbers %d", prefix, forbidden.start))
				continue
			}
			findings = append(findings, fmt.Sprintf("%s numbers %d to %d", prefix, forbidden.start, forbidden.end-1))
		}
	}
	return findings
}
