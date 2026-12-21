package testutil

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"unicode/utf8"

	environmentvariablev1connect "buf.build/gen/go/openstatus/api/connectrpc/go/openstatus/environment_variable/v1/environment_variablev1connect"
	environmentvariablev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/environment_variable/v1"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
)

// The fake mirrors the API's environment variable rules (apps/server and
// packages/services/src/environment-variable in openstatusHQ/openstatus)
// independently of the provider, so tests catch the provider disagreeing with
// the server.

const maxFakeEnvironmentVariables = 100

var fakeEnvironmentVariableKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// The value is stored as written: the API never trims it.
func validateFakeEnvironmentVariableValue(value string) error {
	if n := utf8.RuneCountInString(value); n < 1 || n > 8192 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("value must be 1 to 8192 characters"))
	}
	return nil
}

// EnvironmentVariable returns a copy of the stored variable, or nil when the
// key has none.
func (f *Fake) EnvironmentVariable(key string) *environmentvariablev1.EnvironmentVariable {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.environmentVariables[key]
	if !ok {
		return nil
	}
	return proto.CloneOf(v)
}

// SeedEnvironmentVariable stores a variable as if the workspace had written it
// in the dashboard, outside Terraform. An existing key gets the new value.
func (f *Fake) SeedEnvironmentVariable(key, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.environmentVariables[key]; ok {
		v.SetValue(value)
		v.SetUpdatedAt("2026-01-02T00:00:00Z")
		return
	}
	v := &environmentvariablev1.EnvironmentVariable{}
	v.SetKey(key)
	v.SetValue(value)
	v.SetCreatedAt(fixedTimestamp)
	v.SetUpdatedAt(fixedTimestamp)
	f.environmentVariables[key] = v
}

// RemoveEnvironmentVariable simulates an out-of-band deletion.
func (f *Fake) RemoveEnvironmentVariable(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.environmentVariables, key)
}

type environmentVariableService struct {
	environmentvariablev1connect.UnimplementedEnvironmentVariableServiceHandler
	f *Fake
}

func (s *environmentVariableService) ListEnvironmentVariables(_ context.Context, _ *connect.Request[environmentvariablev1.ListEnvironmentVariablesRequest]) (*connect.Response[environmentvariablev1.ListEnvironmentVariablesResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	keys := make([]string, 0, len(s.f.environmentVariables))
	for key := range s.f.environmentVariables {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	variables := make([]*environmentvariablev1.EnvironmentVariable, 0, len(keys))
	for _, key := range keys {
		variables = append(variables, proto.CloneOf(s.f.environmentVariables[key]))
	}

	resp := &environmentvariablev1.ListEnvironmentVariablesResponse{}
	resp.SetEnvironmentVariables(variables)
	return connect.NewResponse(resp), nil
}

func (s *environmentVariableService) GetEnvironmentVariable(_ context.Context, req *connect.Request[environmentvariablev1.GetEnvironmentVariableRequest]) (*connect.Response[environmentvariablev1.GetEnvironmentVariableResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	v, ok := s.f.environmentVariables[req.Msg.GetKey()]
	if !ok {
		return nil, notFound("environment variable", req.Msg.GetKey())
	}

	resp := &environmentvariablev1.GetEnvironmentVariableResponse{}
	resp.SetEnvironmentVariable(proto.CloneOf(v))
	return connect.NewResponse(resp), nil
}

func (s *environmentVariableService) CreateEnvironmentVariable(_ context.Context, req *connect.Request[environmentvariablev1.CreateEnvironmentVariableRequest]) (*connect.Response[environmentvariablev1.CreateEnvironmentVariableResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	key, value := req.Msg.GetKey(), req.Msg.GetValue()
	if !fakeEnvironmentVariableKey.MatchString(key) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a key starts with a letter or an underscore and uses letters, digits and underscores"))
	}
	if err := validateFakeEnvironmentVariableValue(value); err != nil {
		return nil, err
	}
	// A taken key is a conflict, which the API reports as failed_precondition.
	if _, ok := s.f.environmentVariables[key]; ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("an environment variable %s already exists", key))
	}
	if len(s.f.environmentVariables) >= maxFakeEnvironmentVariables {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("environment-variables limit reached (100)"))
	}

	v := &environmentvariablev1.EnvironmentVariable{}
	v.SetKey(key)
	v.SetValue(value)
	v.SetCreatedAt(fixedTimestamp)
	v.SetUpdatedAt(fixedTimestamp)
	s.f.environmentVariables[key] = v

	resp := &environmentvariablev1.CreateEnvironmentVariableResponse{}
	resp.SetEnvironmentVariable(proto.CloneOf(v))
	return connect.NewResponse(resp), nil
}

func (s *environmentVariableService) UpdateEnvironmentVariable(_ context.Context, req *connect.Request[environmentvariablev1.UpdateEnvironmentVariableRequest]) (*connect.Response[environmentvariablev1.UpdateEnvironmentVariableResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	key, value := req.Msg.GetKey(), req.Msg.GetValue()
	if err := validateFakeEnvironmentVariableValue(value); err != nil {
		return nil, err
	}
	// Update never creates: an unknown key is not found.
	v, ok := s.f.environmentVariables[key]
	if !ok {
		return nil, notFound("environment variable", key)
	}
	if v.GetValue() != value {
		v.SetValue(value)
		v.SetUpdatedAt("2026-01-02T00:00:00Z")
	}

	resp := &environmentvariablev1.UpdateEnvironmentVariableResponse{}
	resp.SetEnvironmentVariable(proto.CloneOf(v))
	return connect.NewResponse(resp), nil
}

func (s *environmentVariableService) DeleteEnvironmentVariable(_ context.Context, req *connect.Request[environmentvariablev1.DeleteEnvironmentVariableRequest]) (*connect.Response[environmentvariablev1.DeleteEnvironmentVariableResponse], error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()

	key := req.Msg.GetKey()
	if _, ok := s.f.environmentVariables[key]; !ok {
		return nil, notFound("environment variable", key)
	}
	delete(s.f.environmentVariables, key)

	resp := &environmentvariablev1.DeleteEnvironmentVariableResponse{}
	resp.SetSuccess(true)
	return connect.NewResponse(resp), nil
}
