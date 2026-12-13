package unifi

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// cloudTemplateValues has the member list every go-unifi <Type>CloudTemplate
// struct shares, in the same order, so each converts to it directly. A
// struct that gains or loses a member stops converting and fails the build.
type cloudTemplateValues struct {
	AllowOverrides  bool
	ConfigID        string
	Detached        bool
	OrchestrationID string
	OrganizationID  string
	RevisionID      string
	TemplateID      string
}

// cloudTemplateModel has the member list of every generated
// <surface>CloudTemplateModel, so each converts from it directly. It carries
// no tfsdk tags: conversion ignores them, and an untagged struct is no
// candidate model for the schema-model agreement check.
type cloudTemplateModel struct {
	AllowOverrides  types.Bool
	ConfigID        types.String
	Detached        types.Bool
	OrchestrationID types.String
	OrganizationID  types.String
	RevisionID      types.String
	TemplateID      types.String
}

// cloudTemplateModelOf decodes a surface's cloud_template. The attribute is
// Computed-only, so each descriptor wraps its field in ReadOnly and nothing
// ever encodes one. An empty string reads as null.
func cloudTemplateModelOf(v cloudTemplateValues) cloudTemplateModel {
	return cloudTemplateModel{
		AllowOverrides:  types.BoolValue(v.AllowOverrides),
		ConfigID:        util.StringValueOrNull(v.ConfigID),
		Detached:        types.BoolValue(v.Detached),
		OrchestrationID: util.StringValueOrNull(v.OrchestrationID),
		OrganizationID:  util.StringValueOrNull(v.OrganizationID),
		RevisionID:      util.StringValueOrNull(v.RevisionID),
		TemplateID:      util.StringValueOrNull(v.TemplateID),
	}
}
