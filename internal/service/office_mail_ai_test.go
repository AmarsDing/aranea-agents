package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	officev1 "aranea-agents/api/kratos/office/v1"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

type stubMailAIServer struct {
	officev1.UnimplementedOfficeMailServiceServer
	gotDraftID    string
	gotDraftInst  string
	gotClassifyID string
}

func (s *stubMailAIServer) GenerateReplyDraft(_ context.Context, req *officev1.GenerateReplyDraftRequest) (*officev1.GenerateReplyDraftResponse, error) {
	s.gotDraftID = req.GetId()
	s.gotDraftInst = req.GetInstruction()
	return &officev1.GenerateReplyDraftResponse{
		Subject: "Re: Hi",
		To:      "a@b.com",
		Body:    "Hello back",
		Source:  "llm",
	}, nil
}

func (s *stubMailAIServer) ClassifyMessage(_ context.Context, req *officev1.ClassifyMessageRequest) (*officev1.ClassifyMessageResponse, error) {
	s.gotClassifyID = req.GetId()
	return &officev1.ClassifyMessageResponse{
		Quadrant: "Q1",
		Label:    "重要且紧急",
		Reason:   "urgent",
		Source:   "heuristic",
	}, nil
}

func TestOfficeMailHTTP_AIRoutes(t *testing.T) {
	srv := kratoshttp.NewServer()
	stub := &stubMailAIServer{}
	officev1.RegisterOfficeMailServiceHTTPServer(srv, stub)

	t.Run("draftReply", func(t *testing.T) {
		body := bytes.NewBufferString(`{"id":"om_123","instruction":"简短回复"}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/office/mail/messages/om_123:draftReply", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("draftReply status=%d body=%s", rec.Code, rec.Body.String())
		}
		if stub.gotDraftID != "om_123" || stub.gotDraftInst != "简短回复" {
			t.Fatalf("unexpected req: id=%q inst=%q", stub.gotDraftID, stub.gotDraftInst)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp["body"] != "Hello back" {
			t.Fatalf("unexpected body: %v", resp)
		}
	})

	t.Run("classify", func(t *testing.T) {
		body := bytes.NewBufferString(`{"id":"om_456"}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/office/mail/messages/om_456:classify", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("classify status=%d body=%s", rec.Code, rec.Body.String())
		}
		if stub.gotClassifyID != "om_456" {
			t.Fatalf("unexpected classify id=%q", stub.gotClassifyID)
		}
	})
}
