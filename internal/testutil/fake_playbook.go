package testutil

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	playbookv1connect "buf.build/gen/go/openstatus/api/connectrpc/go/openstatus/playbook/v1/playbookv1connect"
	playbookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/playbook/v1"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
)

// The fake mirrors the API's playbook rules (apps/server and
// packages/services/src/playbook in openstatusHQ/openstatus) independently of
// the provider, so tests catch the provider disagreeing with the server.

// fakeSuggestedOrder lists the slugs the dashboard suggests, in the order the
// API lists them ahead of every other playbook. They are written like any
// other slug.
var fakeSuggestedOrder = []string{"incident-response", "status-page", "maintenance-windows", "postmortem"}

// fakeTrim is JavaScript's String.prototype.trim, which the API applies.
func fakeTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680', '\u2028', '\u2029',
			'\u202f', '\u205f', '\u3000', '\ufeff':
			return true
		}
		return r >= '\u2000' && r <= '\u200a'
	})
}

var fakeVariableRef = regexp.MustCompile(`\{\{\s*([a-z0-9_]{1,64})\s*\}\}`)

// fakeStoredVariables keeps the trimmed, non-empty values of the variables
// the content uses, and drops everything else, like the API does.
func fakeStoredVariables(content string, variables map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range fakeVariableRef.FindAllStringSubmatch(content, -1) {
		if v := fakeTrim(variables[m[1]]); v != "" {
			out[m[1]] = v
		}
	}
	return out
}

// Playbook returns a copy of the stored playbook, or nil when the slug has
// none. It is a copy so test checks never race with the server's handlers.
func (f *Fake) Playbook(slug string) *playbookv1.Playbook {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.playbooks[slug]
	if !ok {
		return nil
	}
	return proto.CloneOf(p)
}

// SeedPlaybook stores a playbook as if the workspace had written it in the
// dashboard, outside Terraform.
func (f *Fake) SeedPlaybook(slug, title, description, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	(&playbookService{f: f}).insert(slug, title, description, content, nil)
}

type playbookService struct {
	playbookv1connect.UnimplementedPlaybookServiceHandler
	f *Fake
}

func (s *playbookService) insert(slug, title, description, content string, variables map[string]string) *playbookv1.Playbook {
	p := &playbookv1.Playbook{}
	p.SetSlug(slug)
	p.SetTitle(fakeTrim(title))
	p.SetDescription(fakeTrim(description))
	p.SetContent(fakeTrim(content))
	p.SetVariables(fakeStoredVariables(content, variables))
	p.SetCreatedAt(fixedTimestamp)
	p.SetUpdatedAt(fixedTimestamp)
	s.f.playbooks[slug] = p
	s.f.playbookOrder = append(s.f.playbookOrder, slug)
	return p
}

func (s *playbookService) ListPlaybooks(_ context.Context, _ *connect.Request[playbookv1.ListPlaybooksRequest]) (*connect.Response[playbookv1.ListPlaybooksResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	// Suggested slugs first in their fixed order, then the rest by age.
	var ordered []string
	for _, slug := range fakeSuggestedOrder {
		if _, ok := s.f.playbooks[slug]; ok {
			ordered = append(ordered, slug)
		}
	}
	for _, slug := range s.f.playbookOrder {
		if !slices.Contains(fakeSuggestedOrder, slug) {
			ordered = append(ordered, slug)
		}
	}

	summaries := make([]*playbookv1.PlaybookSummary, 0, len(ordered))
	for _, slug := range ordered {
		p := s.f.playbooks[slug]
		summary := &playbookv1.PlaybookSummary{}
		summary.SetSlug(p.GetSlug())
		summary.SetTitle(p.GetTitle())
		summary.SetDescription(p.GetDescription())
		summary.SetCreatedAt(p.GetCreatedAt())
		summary.SetUpdatedAt(p.GetUpdatedAt())
		summaries = append(summaries, summary)
	}

	resp := &playbookv1.ListPlaybooksResponse{}
	resp.SetPlaybooks(summaries)
	return connect.NewResponse(resp), nil
}

func (s *playbookService) GetPlaybook(_ context.Context, req *connect.Request[playbookv1.GetPlaybookRequest]) (*connect.Response[playbookv1.GetPlaybookResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	p, ok := s.f.playbooks[req.Msg.GetSlug()]
	if !ok {
		return nil, notFound("playbook", req.Msg.GetSlug())
	}
	resp := &playbookv1.GetPlaybookResponse{}
	resp.SetPlaybook(proto.CloneOf(p))
	return connect.NewResponse(resp), nil
}

func (s *playbookService) CreatePlaybook(_ context.Context, req *connect.Request[playbookv1.CreatePlaybookRequest]) (*connect.Response[playbookv1.CreatePlaybookResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	m := req.Msg
	if fakeTrim(m.GetTitle()) == "" || fakeTrim(m.GetDescription()) == "" || fakeTrim(m.GetContent()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("title, description and content are required"))
	}
	if _, ok := s.f.playbooks[m.GetSlug()]; ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("A %s playbook already exists.", m.GetSlug()))
	}

	p := s.insert(m.GetSlug(), m.GetTitle(), m.GetDescription(), m.GetContent(), m.GetVariables())

	resp := &playbookv1.CreatePlaybookResponse{}
	resp.SetPlaybook(proto.CloneOf(p))
	return connect.NewResponse(resp), nil
}

func (s *playbookService) UpdatePlaybook(_ context.Context, req *connect.Request[playbookv1.UpdatePlaybookRequest]) (*connect.Response[playbookv1.UpdatePlaybookResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	m := req.Msg
	if fakeTrim(m.GetContent()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a playbook cannot be empty"))
	}

	resp := &playbookv1.UpdatePlaybookResponse{}

	p, ok := s.f.playbooks[m.GetSlug()]
	if !ok {
		return nil, notFound("playbook", m.GetSlug())
	}

	if m.HasTitle() {
		p.SetTitle(fakeTrim(m.GetTitle()))
	}
	if m.HasDescription() {
		p.SetDescription(fakeTrim(m.GetDescription()))
	}
	p.SetContent(fakeTrim(m.GetContent()))
	p.SetVariables(fakeStoredVariables(m.GetContent(), m.GetVariables()))
	p.SetUpdatedAt("2026-01-02T00:00:00Z")

	resp.SetPlaybook(proto.CloneOf(p))
	return connect.NewResponse(resp), nil
}

func (s *playbookService) DeletePlaybook(_ context.Context, req *connect.Request[playbookv1.DeletePlaybookRequest]) (*connect.Response[playbookv1.DeletePlaybookResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	slug := req.Msg.GetSlug()
	if _, ok := s.f.playbooks[slug]; !ok {
		return nil, notFound("playbook", slug)
	}
	delete(s.f.playbooks, slug)
	s.f.playbookOrder = slices.DeleteFunc(s.f.playbookOrder, func(v string) bool { return v == slug })

	resp := &playbookv1.DeletePlaybookResponse{}
	resp.SetSuccess(true)
	return connect.NewResponse(resp), nil
}
