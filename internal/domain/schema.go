package domain

import (
	"errors"
	"regexp"
	"strings"
)

// NamespacePrefix starts the namespace of every ISO 20022 message.
const NamespacePrefix = "urn:iso:std:iso:20022:tech:xsd:"

// Where a schema came from.
const (
	SourceBundled = "bundled"
	SourceUser    = "user"
)

// ErrNoSchemas explains how to configure the validator when it has nothing to check against.
var ErrNoSchemas = errors.New("no XSD schemas are loaded: download the ISO 20022 schemas for your message versions " +
	"(from iso20022.org or Swift MyStandards), put the .xsd files in one directory and start the server with " +
	"--schemas DIR or FEDNOW_LINT_SCHEMAS=DIR")

var messageNamespace = regexp.MustCompile(`^urn:iso:std:iso:20022:tech:xsd:[a-z]{4}\.\d{3}\.\d{3}\.\d{2}$`)

// SchemaInfo describes one XSD file. Error is set when the file could not be loaded,
// in which case nothing is validated against it.
type SchemaInfo struct {
	MessageType string `json:"message_type"`
	Namespace   string `json:"namespace"`
	File        string `json:"file"`
	Source      string `json:"source" jsonschema:"bundled (shipped with the server) or user"`
	UpdatedAt   string `json:"updated_at,omitempty" jsonschema:"when the file was downloaded or last modified, UTC"`
	Error       string `json:"error,omitempty" jsonschema:"why the file was rejected"`
}

// IsMessageNamespace reports whether ns names one version of an ISO 20022 message.
func IsMessageNamespace(ns string) bool { return messageNamespace.MatchString(ns) }

// MessageType turns a namespace into a short name such as pacs.008.001.08.
func MessageType(ns string) string { return strings.TrimPrefix(ns, NamespacePrefix) }
