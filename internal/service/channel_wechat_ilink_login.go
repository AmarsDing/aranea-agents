package service

import (
	"context"
	"strings"
	"time"

	v1 "aranea-agents/api/kratos/channel/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/channel/wechatilink"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// qrLoginPollDeadline bounds the background QR-status polling goroutine.
const qrLoginPollDeadline = 3 * time.Minute

type wechatILinkLoginSession struct {
	qrcode string
	status string
	cancel context.CancelFunc
}

func (s *ChannelService) setWechatILinkLoginSession(channelID, qrcode string, cancel context.CancelFunc) {
	s.wechatLoginMu.Lock()
	defer s.wechatLoginMu.Unlock()
	if s.wechatLoginSessions == nil {
		s.wechatLoginSessions = make(map[string]*wechatILinkLoginSession)
	}
	if prev := s.wechatLoginSessions[channelID]; prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	s.wechatLoginSessions[channelID] = &wechatILinkLoginSession{
		qrcode: qrcode,
		status: wechatilink.QRStatusWait,
		cancel: cancel,
	}
}

func (s *ChannelService) updateWechatILinkLoginStatus(channelID, qrcode, status string) {
	s.wechatLoginMu.Lock()
	defer s.wechatLoginMu.Unlock()
	if sess := s.wechatLoginSessions[channelID]; sess != nil && sess.qrcode == qrcode {
		sess.status = status
	}
}

func (s *ChannelService) getWechatILinkLoginStatus(channelID, qrcode string) (string, bool) {
	s.wechatLoginMu.Lock()
	defer s.wechatLoginMu.Unlock()
	sess := s.wechatLoginSessions[channelID]
	if sess == nil {
		return "", false
	}
	if qrcode != "" && sess.qrcode != qrcode {
		return "", false
	}
	return sess.status, true
}

// WechatILinkLogin starts a QR-code login flow: returns a fresh QR code and
// spawns a background goroutine that waits for scan confirmation, then writes
// the bot_token credential and reloads the runtime.
func (s *ChannelService) WechatILinkLogin(ctx context.Context, req *v1.WechatILinkLoginRequest) (*v1.WechatILinkLoginResponse, error) {
	channelID := strings.TrimSpace(req.GetChannelId())
	if err := s.assertChannelMutateAccess(ctx, channelID); err != nil {
		return nil, err
	}
	cl := wechatilink.NewLoginClient("", s.lg)
	resp, err := cl.GetBotQRCode(ctx)
	if err != nil {
		return nil, err
	}
	s.lg.Info("WeChat iLink 扫码登录发起",
		loggateway.StepID("channel.wechat_ilink.login.start"),
		loggateway.Str("channel_id", channelID),
	)
	pollCtx, cancel := context.WithTimeout(context.Background(), qrLoginPollDeadline)
	s.setWechatILinkLoginSession(channelID, resp.QRCode, cancel)
	safego.Go(context.WithoutCancel(ctx), "channel.wechat_ilink.login_poll", func() {
		defer cancel()
		s.pollWechatILinkQRStatus(pollCtx, channelID, resp.QRCode)
	})
	return &v1.WechatILinkLoginResponse{
		// 透传 iLink 原始 qrcode_img_content（扫码内容，非图片）；前端负责编码成二维码图
		QrcodeDataUrl: resp.QRCodeImgContent,
		QrcodeSession: resp.QRCode,
		Status:        wechatilink.QRStatusWait,
	}, nil
}

// pollWechatILinkQRStatus waits for the user to scan + confirm, then persists
// credentials and triggers a runtime reload so the polling connector starts.
func (s *ChannelService) pollWechatILinkQRStatus(ctx context.Context, channelID, qrcode string) {
	cl := wechatilink.NewLoginClient("", s.lg)
	for ctx.Err() == nil {
		status, err := cl.GetQRCodeStatus(ctx, qrcode)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			s.lg.Warn("WeChat iLink 扫码状态轮询失败",
				loggateway.StepID("channel.wechat_ilink.login.poll_fail"),
				loggateway.Str("channel_id", channelID),
				loggateway.Err(err),
			)
		} else {
			switch status.Status {
			case wechatilink.QRStatusConfirmed:
				if s.completeWechatILinkLogin(ctx, channelID, status.BotToken, status.BaseURL, status.ILinkUserID) {
					s.updateWechatILinkLoginStatus(channelID, qrcode, wechatilink.QRStatusConfirmed)
				}
				return
			case wechatilink.QRStatusExpired:
				s.updateWechatILinkLoginStatus(channelID, qrcode, wechatilink.QRStatusExpired)
				s.lg.Info("WeChat iLink 二维码已过期",
					loggateway.StepID("channel.wechat_ilink.login.expired"),
					loggateway.Str("channel_id", channelID),
				)
				return
			}
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		s.updateWechatILinkLoginStatus(channelID, qrcode, wechatilink.QRStatusExpired)
		s.lg.Warn("WeChat iLink 扫码登录超时放弃",
			loggateway.StepID("channel.wechat_ilink.login.timeout"),
			loggateway.Str("channel_id", channelID),
		)
	}
}

func (s *ChannelService) completeWechatILinkLogin(ctx context.Context, channelID, botToken, baseURL, ilinkUserID string) bool {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, err := s.uc.UpsertCredentials(writeCtx, channelID, []biz.ChannelCredentialInput{
		{CredentialKey: "bot_token", Secret: botToken},
		{CredentialKey: "baseurl", Secret: baseURL},
		{CredentialKey: "ilink_user_id", Secret: ilinkUserID},
	})
	if err != nil {
		s.lg.Error("WeChat iLink 扫码登录凭证写入失败",
			loggateway.StepID("channel.wechat_ilink.login.creds_fail"),
			loggateway.Str("channel_id", channelID),
			loggateway.Err(err),
		)
		return false
	}
	s.lg.Info("WeChat iLink 扫码登录完成",
		loggateway.StepID("channel.wechat_ilink.login.confirmed"),
		loggateway.Str("channel_id", channelID),
	)
	s.reloadRuntime(writeCtx)
	return true
}

// WechatILinkPoll reports whether the QR login has completed (credentials written).
func (s *ChannelService) WechatILinkPoll(ctx context.Context, req *v1.WechatILinkPollRequest) (*v1.WechatILinkPollResponse, error) {
	channelID := strings.TrimSpace(req.GetChannelId())
	if err := s.assertChannelAccess(ctx, channelID); err != nil {
		return nil, err
	}
	qrcodeSession := strings.TrimSpace(req.GetQrcodeSession())
	if status, ok := s.getWechatILinkLoginStatus(channelID, qrcodeSession); ok {
		return &v1.WechatILinkPollResponse{Status: status}, nil
	}
	creds, err := s.uc.ListCredentialsRaw(ctx, channelID)
	if err != nil {
		return nil, err
	}
	for _, c := range creds {
		if c.CredentialKey == "bot_token" && strings.TrimSpace(c.SecretRef) != "" && strings.TrimSpace(c.DeletedAt) == "" {
			return &v1.WechatILinkPollResponse{Status: wechatilink.QRStatusConfirmed}, nil
		}
	}
	return &v1.WechatILinkPollResponse{Status: wechatilink.QRStatusWait}, nil
}
