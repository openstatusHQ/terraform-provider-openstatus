package testutil

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	webhookv1connect "buf.build/gen/go/openstatus/api/connectrpc/go/openstatus/webhook/v1/webhookv1connect"
	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
)

const maxFakeWebhookEndpoints = 10

func validateFakeWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if !strings.HasPrefix(raw, "https://") || strings.ContainsAny(raw, " \t\r\n") || err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("url must be an HTTPS URL"))
	}
	return nil
}

func validateFakeEventTypes(eventTypes []string, required bool) error {
	if required && len(eventTypes) == 0 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("at least one event_type is required"))
	}
	if len(eventTypes) > 50 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("too many event_types"))
	}
	for _, et := range eventTypes {
		if et == "" || et == "webhook.test" {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid event_type: "+et))
		}
	}
	return nil
}

func stripWebhookSecrets(ep *webhookv1.WebhookEndpoint) *webhookv1.WebhookEndpoint {
	out := proto.CloneOf(ep)
	out.ClearSecret()
	out.ClearPreviousSecret()
	out.ClearPreviousSecretExpiresAt()
	return out
}

// WebhookEndpoint returns a copy of the stored endpoint, or nil when not found.
func (f *Fake) WebhookEndpoint(id string) *webhookv1.WebhookEndpoint {
	f.mu.Lock()
	defer f.mu.Unlock()
	ep, ok := f.webhookEndpoints[id]
	if !ok {
		return nil
	}
	return proto.CloneOf(ep)
}

// DisableWebhookEndpoint simulates an out-of-band disable (e.g. 24h failing or 410 Gone).
func (f *Fake) DisableWebhookEndpoint(id string, reason webhookv1.WebhookEndpointDisabledReason, at string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ep, ok := f.webhookEndpoints[id]
	if !ok {
		return
	}
	ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED)
	ep.SetDisabledReason(reason)
	ep.SetDisabledAt(at)
	ep.SetUpdatedAt(at)
}

// RotateWebhookEndpointSecret simulates an out-of-band secret rotation.
func (f *Fake) RotateWebhookEndpointSecret(id, newSecret, expiresAt string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ep, ok := f.webhookEndpoints[id]
	if !ok {
		return
	}
	if ep.HasSecret() {
		ep.SetPreviousSecret(ep.GetSecret())
	}
	ep.SetSecret(newSecret)
	ep.SetPreviousSecretExpiresAt(expiresAt)
}

// RemoveWebhookEndpoint simulates an out-of-band deletion.
func (f *Fake) RemoveWebhookEndpoint(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.webhookEndpoints, id)
	f.webhookEndpointOrder = slices.DeleteFunc(f.webhookEndpointOrder, func(v string) bool { return v == id })
}

type webhookService struct {
	webhookv1connect.UnimplementedWebhookServiceHandler
	f *Fake
}

func (s *webhookService) CreateWebhookEndpoint(_ context.Context, req *connect.Request[webhookv1.CreateWebhookEndpointRequest]) (*connect.Response[webhookv1.CreateWebhookEndpointResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	m := req.Msg
	if err := validateFakeWebhookURL(m.GetUrl()); err != nil {
		return nil, err
	}
	if err := validateFakeEventTypes(m.GetEventTypes(), true); err != nil {
		return nil, err
	}
	if len(s.f.webhookEndpoints) >= maxFakeWebhookEndpoints {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("maximum of 10 webhook endpoints reached"))
	}

	id := s.f.nextID("wh")
	ep := &webhookv1.WebhookEndpoint{}
	ep.SetId(id)
	ep.SetUrl(m.GetUrl())
	if m.HasDescription() {
		ep.SetDescription(m.GetDescription())
	}
	ep.SetEventTypes(slices.Clone(m.GetEventTypes()))
	ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE)
	ep.SetSecret("whsec_secret-" + id)
	ep.SetCreatedAt(fixedTimestamp)
	ep.SetUpdatedAt(fixedTimestamp)

	s.f.webhookEndpoints[id] = ep
	s.f.webhookEndpointOrder = append(s.f.webhookEndpointOrder, id)

	resp := &webhookv1.CreateWebhookEndpointResponse{}
	resp.SetEndpoint(proto.CloneOf(ep))
	return connect.NewResponse(resp), nil
}

func (s *webhookService) GetWebhookEndpoint(_ context.Context, req *connect.Request[webhookv1.GetWebhookEndpointRequest]) (*connect.Response[webhookv1.GetWebhookEndpointResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	ep, ok := s.f.webhookEndpoints[req.Msg.GetId()]
	if !ok {
		return nil, notFound("webhook endpoint", req.Msg.GetId())
	}

	resp := &webhookv1.GetWebhookEndpointResponse{}
	resp.SetEndpoint(proto.CloneOf(ep))
	return connect.NewResponse(resp), nil
}

func (s *webhookService) ListWebhookEndpoints(_ context.Context, _ *connect.Request[webhookv1.ListWebhookEndpointsRequest]) (*connect.Response[webhookv1.ListWebhookEndpointsResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	endpoints := make([]*webhookv1.WebhookEndpoint, 0, len(s.f.webhookEndpointOrder))
	for _, id := range s.f.webhookEndpointOrder {
		if ep, ok := s.f.webhookEndpoints[id]; ok {
			endpoints = append(endpoints, stripWebhookSecrets(ep))
		}
	}

	resp := &webhookv1.ListWebhookEndpointsResponse{}
	resp.SetEndpoints(endpoints)
	return connect.NewResponse(resp), nil
}

func (s *webhookService) UpdateWebhookEndpoint(_ context.Context, req *connect.Request[webhookv1.UpdateWebhookEndpointRequest]) (*connect.Response[webhookv1.UpdateWebhookEndpointResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	m := req.Msg
	if m.Has_Description() && m.HasClearDescription() && m.GetClearDescription() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("set either description or clear_description, not both"))
	}

	ep, ok := s.f.webhookEndpoints[m.GetId()]
	if !ok {
		return nil, notFound("webhook endpoint", m.GetId())
	}

	if m.HasUrl() {
		if err := validateFakeWebhookURL(m.GetUrl()); err != nil {
			return nil, err
		}
		ep.SetUrl(m.GetUrl())
	}
	if m.HasClearDescription() && m.GetClearDescription() {
		ep.ClearDescription()
	} else if m.Has_Description() {
		ep.SetDescription(m.Get_Description())
	}
	if len(m.GetEventTypes()) > 0 {
		if err := validateFakeEventTypes(m.GetEventTypes(), false); err != nil {
			return nil, err
		}
		ep.SetEventTypes(slices.Clone(m.GetEventTypes()))
	}
	if m.HasStatus() {
		switch m.GetStatus() {
		case webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED:
			ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED)
			ep.SetDisabledReason(webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_MANUAL)
			ep.SetDisabledAt("2026-01-02T00:00:00Z")
		case webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE:
			ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE)
			ep.ClearDisabledReason()
			ep.ClearDisabledAt()
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid status"))
		}
	}
	ep.SetUpdatedAt("2026-01-02T00:00:00Z")

	resp := &webhookv1.UpdateWebhookEndpointResponse{}
	resp.SetEndpoint(stripWebhookSecrets(ep))
	return connect.NewResponse(resp), nil
}

func (s *webhookService) DeleteWebhookEndpoint(_ context.Context, req *connect.Request[webhookv1.DeleteWebhookEndpointRequest]) (*connect.Response[webhookv1.DeleteWebhookEndpointResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	id := req.Msg.GetId()
	if _, ok := s.f.webhookEndpoints[id]; !ok {
		return nil, notFound("webhook endpoint", id)
	}
	delete(s.f.webhookEndpoints, id)
	s.f.webhookEndpointOrder = slices.DeleteFunc(s.f.webhookEndpointOrder, func(v string) bool { return v == id })

	resp := &webhookv1.DeleteWebhookEndpointResponse{}
	resp.SetSuccess(true)
	return connect.NewResponse(resp), nil
}
