package service

import (
	"context"

	v1 "aranea-agents/api/kratos/office/v1"
	"aranea-agents/internal/biz/office"
)

// SetMailAI injects an optional LLM completer for mail E-3 quadrant classification
// and AI reply draft generation.
func (s *OfficeMailService) SetMailAI(ai office.MailAICompleter) {
	if s == nil || s.messages == nil {
		return
	}
	s.messages.SetMailAI(ai)
}

// ClassifyMailQuadrant classifies a user's email into Eisenhower quadrants (Q1..Q4).
func (s *OfficeMailService) ClassifyMailQuadrant(ctx context.Context, messageID string) (office.MailTriageResult, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return office.MailTriageResult{}, mailErr(err)
	}
	res, err := s.messages.ClassifyMessageQuadrant(ctx, userID, messageID)
	if err != nil {
		return office.MailTriageResult{}, mailErr(err)
	}
	return res, nil
}

// GenerateMailReplyDraft generates an AI or template reply draft for a user's email.
func (s *OfficeMailService) GenerateMailReplyDraft(ctx context.Context, messageID, instruction string) (office.MailReplyDraft, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return office.MailReplyDraft{}, mailErr(err)
	}
	draft, err := s.messages.GenerateReplyDraft(ctx, userID, messageID, instruction)
	if err != nil {
		return office.MailReplyDraft{}, mailErr(err)
	}
	return draft, nil
}

// ClassifyMessage RPC: 返回邮件四象限分拣结果（Q1..Q4 + 理由）。
func (s *OfficeMailService) ClassifyMessage(ctx context.Context, req *v1.ClassifyMessageRequest) (*v1.ClassifyMessageResponse, error) {
	res, err := s.ClassifyMailQuadrant(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &v1.ClassifyMessageResponse{
		Quadrant: res.Quadrant,
		Label:    res.Label,
		Reason:   res.Reason,
		Source:   res.Source,
	}, nil
}

// GenerateReplyDraft RPC: 生成回复草稿（仅返回草稿文本，不直接发信）。
func (s *OfficeMailService) GenerateReplyDraft(ctx context.Context, req *v1.GenerateReplyDraftRequest) (*v1.GenerateReplyDraftResponse, error) {
	draft, err := s.GenerateMailReplyDraft(ctx, req.GetId(), req.GetInstruction())
	if err != nil {
		return nil, err
	}
	return &v1.GenerateReplyDraftResponse{
		Subject: draft.Subject,
		To:      draft.To,
		Body:    draft.Body,
		Source:  draft.Source,
	}, nil
}

// ComposeAssist RPC: 全场景写信辅助（新建起草、回复、商务正式、精炼、委婉、中英互译；仅返回草稿文本，不直接发信）。
func (s *OfficeMailService) ComposeAssist(ctx context.Context, req *v1.ComposeAssistRequest) (*v1.ComposeAssistResponse, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	res, err := s.messages.ComposeAssist(ctx, userID, office.MailComposeAssistInput{
		Mode:        req.GetMode(),
		Instruction: req.GetInstruction(),
		Subject:     req.GetSubject(),
		Body:        req.GetBody(),
		ReplyToID:   req.GetReplyToId(),
	})
	if err != nil {
		return nil, mailErr(err)
	}
	return &v1.ComposeAssistResponse{
		Subject: res.Subject,
		Body:    res.Body,
		Source:  res.Source,
	}, nil
}
