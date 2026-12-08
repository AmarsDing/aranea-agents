package service

import (
	"context"
	"time"

	"google.golang.org/genproto/googleapis/api/httpbody"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "aranea-agents/api/kratos/office/v1"
	"aranea-agents/internal/biz/office"
	"aranea-agents/pkg/apierror"
)

// GetICalFeed 公开 feed（proto public:true，不经 JWT 中间件）：token-in-path
// 即凭据；吊销/未知 → 401。输出 text/calendar。
func (s *OfficeScheduleService) GetICalFeed(ctx context.Context, req *v1.GetICalFeedRequest) (*httpbody.HttpBody, error) {
	body, err := s.ical.RenderFeed(ctx, req.GetToken(), time.Now())
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &httpbody.HttpBody{ContentType: "text/calendar; charset=utf-8", Data: []byte(body)}, nil
}

// OfficeNotifyService 通知中心 MVP（只读 + 已读管理；写路径不开放）。
type OfficeNotifyService struct {
	v1.UnimplementedOfficeNotifyServiceServer
	notify *office.NotifyUsecase
}

func NewOfficeNotifyService(n *office.NotifyUsecase) *OfficeNotifyService {
	return &OfficeNotifyService{notify: n}
}

func (s *OfficeNotifyService) ListNotifications(ctx context.Context, req *v1.ListNotificationsRequest) (*v1.ListNotificationsResponse, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	items, total, unread, err := s.notify.List(ctx, userID, req.GetUnreadOnly(), int(req.GetPage()), int(req.GetPageSize()))
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	out := &v1.ListNotificationsResponse{
		Items:       make([]*v1.OfficeNotification, 0, len(items)),
		Total:       total,
		UnreadCount: unread,
	}
	for _, n := range items {
		out.Items = append(out.Items, &v1.OfficeNotification{
			Id:        n.ID,
			UserId:    n.UserID,
			Kind:      n.Kind,
			Title:     n.Title,
			Body:      n.Body,
			Link:      n.Link,
			Read:      n.Read,
			CreatedAt: timestamppb.New(n.CreatedAt),
		})
	}
	return out, nil
}

func (s *OfficeNotifyService) DismissNotification(ctx context.Context, req *v1.DismissNotificationRequest) (*emptypb.Empty, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	if err := s.notify.Dismiss(ctx, req.GetId(), userID); err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *OfficeNotifyService) MarkAllNotificationsRead(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	if err := s.notify.MarkAllRead(ctx, userID); err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &emptypb.Empty{}, nil
}

// OfficeAppsService 应用启动器（K-5）。
type OfficeAppsService struct {
	v1.UnimplementedOfficeAppsServiceServer
	apps *office.AppsUsecase
}

func NewOfficeAppsService(a *office.AppsUsecase) *OfficeAppsService {
	return &OfficeAppsService{apps: a}
}

func appToProto(a *office.App) *v1.OfficeApp {
	kind := a.Kind
	if kind == "" {
		kind = office.AppKindWeb
	}
	authMode := a.AuthMode
	if authMode == "" {
		authMode = office.AppAuthModeNone
	}
	return &v1.OfficeApp{
		Id:                 a.ID,
		WorkspaceId:        a.WorkspaceID,
		Name:               a.Name,
		Url:                a.URL,
		Icon:               a.Icon,
		GroupName:          a.GroupName,
		SortOrder:          int32(a.SortOrder),
		CreatedAt:          timestamppb.New(a.CreatedAt),
		Kind:               kind,
		TargetPath:         a.TargetPath,
		LaunchArgs:         a.LaunchArgs,
		WorkingDir:         a.WorkingDir,
		IconData:           a.IconData,
		AuthMode:           authMode,
		AuthUsername:       a.AuthUsername,
		HasAuthSecret:      a.HasAuthSecret(),
		PersistSession:     a.PersistSession,
		AuthLoginUrl:       a.AuthLoginURL,
		AuthUserSelector:   a.AuthUserSelector,
		AuthPassSelector:   a.AuthPassSelector,
		AuthSubmitSelector: a.AuthSubmitSelector,
		AuthHeaderName:     a.AuthHeaderName,
		AuthAutoSubmit:     a.AuthAutoSubmit,
	}
}

func (s *OfficeAppsService) ListApps(ctx context.Context, _ *emptypb.Empty) (*v1.ListAppsResponse, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	apps, err := s.apps.List(ctx, ws)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	out := &v1.ListAppsResponse{Items: make([]*v1.OfficeApp, 0, len(apps))}
	for _, a := range apps {
		out.Items = append(out.Items, appToProto(a))
	}
	return out, nil
}

func (s *OfficeAppsService) UpsertApp(ctx context.Context, req *v1.UpsertAppRequest) (*v1.OfficeApp, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	a, err := s.apps.UpsertWithAuth(ctx, &office.App{
		ID:                 req.GetId(),
		WorkspaceID:        ws,
		Name:               req.GetName(),
		URL:                req.GetUrl(),
		Icon:               req.GetIcon(),
		GroupName:          req.GetGroupName(),
		SortOrder:          int(req.GetSortOrder()),
		Kind:               req.GetKind(),
		TargetPath:         req.GetTargetPath(),
		LaunchArgs:         req.GetLaunchArgs(),
		WorkingDir:         req.GetWorkingDir(),
		IconData:           req.GetIconData(),
		AuthMode:           req.GetAuthMode(),
		AuthUsername:       req.GetAuthUsername(),
		PersistSession:     req.GetPersistSession(),
		AuthLoginURL:       req.GetAuthLoginUrl(),
		AuthUserSelector:   req.GetAuthUserSelector(),
		AuthPassSelector:   req.GetAuthPassSelector(),
		AuthSubmitSelector: req.GetAuthSubmitSelector(),
		AuthHeaderName:     req.GetAuthHeaderName(),
		AuthAutoSubmit:     req.GetAuthAutoSubmit(),
	}, office.AppAuthSecretInput{
		PlainSecret: req.GetAuthSecret(),
		ClearSecret: req.GetClearAuthSecret(),
	})
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	return appToProto(a), nil
}

func (s *OfficeAppsService) DeleteApp(ctx context.Context, req *v1.DeleteAppRequest) (*emptypb.Empty, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	if err := s.apps.Delete(ctx, req.GetId(), ws); err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *OfficeAppsService) FetchWebIcon(ctx context.Context, req *v1.FetchWebIconRequest) (*v1.FetchWebIconResponse, error) {
	if _, _, err := officeSubject(ctx); err != nil {
		return nil, apierror.ToKratos(err)
	}
	res, err := s.apps.FetchWebIcon(ctx, req.GetUrl())
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &v1.FetchWebIconResponse{
		IconData:    res.IconData,
		PageTitle:   res.PageTitle,
		ResolvedUrl: res.ResolvedURL,
	}, nil
}

func (s *OfficeAppsService) ImportShortcut(ctx context.Context, req *v1.ImportShortcutRequest) (*v1.OfficeApp, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	a, err := s.apps.ImportShortcut(ctx, ws, req.GetFilename(), req.GetContent(), req.GetLocalPath(), req.GetGroupName())
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	return appToProto(a), nil
}

func (s *OfficeAppsService) LaunchApp(ctx context.Context, req *v1.LaunchAppRequest) (*v1.LaunchAppResponse, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	name, err := s.apps.Launch(ctx, ws, req.GetId())
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &v1.LaunchAppResponse{
		Launched: true,
		Message:  name,
	}, nil
}

func (s *OfficeAppsService) ClearAppSession(ctx context.Context, req *v1.ClearAppSessionRequest) (*emptypb.Empty, error) {
	_, ws, err := officeSubject(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	if err := s.apps.ClearSession(ctx, ws, req.GetId()); err != nil {
		return nil, apierror.ToKratos(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *OfficeAppsService) ListLocalShortcuts(ctx context.Context, _ *emptypb.Empty) (*v1.ListLocalShortcutsResponse, error) {
	if _, _, err := officeSubject(ctx); err != nil {
		return nil, apierror.ToKratos(err)
	}
	items, err := s.apps.ListLocalShortcuts(ctx)
	if err != nil {
		return nil, apierror.ToKratos(err)
	}
	out := &v1.ListLocalShortcutsResponse{Items: make([]*v1.LocalShortcut, 0, len(items))}
	for _, it := range items {
		out.Items = append(out.Items, &v1.LocalShortcut{
			Name:         it.Name,
			ShortcutPath: it.ShortcutPath,
			TargetPath:   it.TargetPath,
			Source:       it.Source,
		})
	}
	return out, nil
}
