package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// ReadLocalStatus uses the same Unix-only HTTP route as local onboarding.
func ReadLocalStatus(ctx context.Context, socket string) ([]byte, error) {
	return localBootstrap(ctx, socket, "status", "", nil)
}

// LocalSetupRequest is private to the installer and its API-UID helper.
type LocalSetupRequest struct {
	Token, Account, Password string
	ChallengeID              work.ID
	TOTP                     string
}

type LocalChallenge = server.BootstrapChallenge

type LocalSetupReply struct {
	Challenge *LocalChallenge
	Result    *server.BootstrapResult
	Code      errcode.Code
}

// SubmitLocalSetup sends one of the two fixed OpenAPI requests. Never replay
// either POST, even if the server closes the socket before sending its reply.
func SubmitLocalSetup(ctx context.Context, socket string, input LocalSetupRequest) (reply LocalSetupReply) {
	var body any
	operation := "begin"
	if input.ChallengeID == (work.ID{}) {
		body = server.BootstrapBegin{Account: input.Account, Password: &input.Password}
	} else {
		operation = "complete"
		body = server.BootstrapComplete{ChallengeId: server.UID(input.ChallengeID), Totp: &input.TOTP}
	}
	data, err := localBootstrap(ctx, socket, operation, input.Token, body)
	defer clear(data)
	if err != nil {
		reply.Code = errcode.Of(err)
		return reply
	}
	if operation == "begin" {
		err = json.Unmarshal(data, &reply.Challenge)
	} else {
		err = json.Unmarshal(data, &reply.Result)
	}
	if err != nil {
		return LocalSetupReply{Code: errcode.PLATFORM002}
	}
	return reply
}

func localBootstrap(parent context.Context, socket, operation, token string, body any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return cpipc.DialLocalOperator(ctx, socket)
		},
		DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
	}
	method := http.MethodGet
	var payload []byte
	if body != nil {
		method = http.MethodPost
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
		defer clear(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://unix.invalid/api/v1/bootstrap/"+operation, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	const maximum = 64 << 10
	data, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil || len(data) > maximum || !json.Valid(data) {
		clear(data)
		return nil, errcode.PLATFORM002
	}
	if response.StatusCode != http.StatusOK {
		defer clear(data)
		var problem server.Problem
		if json.Unmarshal(data, &problem) == nil && problem.Code != "" {
			return nil, errcode.Code(problem.Code)
		}
		return nil, errcode.PLATFORM002
	}
	return data, nil
}
