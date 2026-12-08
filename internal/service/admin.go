package service

import (
	v1 "aranea-agents/api/kratos/admin/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"

	"go.einride.tech/aip/fieldmask"
	"go.einride.tech/aip/filtering"
	"go.einride.tech/aip/ordering"
	"go.einride.tech/aip/pagination"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// encodePassword hashes a plain password with bcrypt. Returns ("", nil) when
// the input is empty so callers can distinguish "no password change" from
// "set password to empty". Returns 400 BadRequest when raw exceeds bcrypt's
// 72-byte limit instead of panicking.
func encodePassword(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) > biz.MaxPasswordLength {
		return "", apierror.BadRequest("ADMIN", "password exceeds maximum length of 72 bytes")
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	if err != nil {
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return "", apierror.BadRequest("ADMIN", "password exceeds maximum length of 72 bytes")
		}
		return "", apierror.Internal("ADMIN", "failed to hash password")
	}
	return string(hashed), nil
}

func validatePasswordBounds(raw string) error {
	if strings.TrimSpace(raw) == "" || len(raw) < biz.MinPasswordLength {
		return apierror.BadRequest("ADMIN", fmt.Sprintf("password must be at least %d bytes", biz.MinPasswordLength))
	}
	if len(raw) > biz.MaxPasswordLength {
		return apierror.BadRequest("ADMIN", "password exceeds maximum length of 72 bytes")
	}
	return nil
}

func convertAdmin(m *biz.Admin) *v1.Admin {
	return &v1.Admin{
		Id:          m.ID,
		Name:        m.Name,
		Email:       m.Email,
		Avatar:      m.Avatar,
		Access:      m.Access,
		WorkspaceId: m.WorkspaceID,
		CreateTime:  timestamppb.New(m.CreateTime),
		UpdateTime:  timestamppb.New(m.UpdateTime),
		ForceReset:  m.ForceReset,
	}
}

// AdminService is a greeter service.
type AdminService struct {
	v1.UnimplementedAdminServiceServer

	uc *biz.AdminUsecase
	lg loggateway.Logger
}

func NewAdminService(uc *biz.AdminUsecase, lg loggateway.Logger) *AdminService {
	return &AdminService{uc: uc, lg: lg}
}

// Current implements auth current admin retrieval.
func (s *AdminService) Current(ctx context.Context, req *emptypb.Empty) (*v1.Admin, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	admin, err := s.uc.GetAdmin(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	return convertAdmin(admin), nil
}

// Login implements auth login.
func (s *AdminService) Login(ctx context.Context, req *v1.LoginRequest) (*v1.Admin, error) {
	var (
		err    error
		admin  *biz.Admin
		method string
	)
	switch v := req.Identity.(type) {
	case *v1.LoginRequest_Username:
		method = "username"
		admin, err = s.uc.LoginByUsername(ctx, v.Username, req.Password)
		if err != nil {
			return nil, err
		}
	case *v1.LoginRequest_Email:
		method = "email"
		admin, err = s.uc.LoginByEmail(ctx, v.Email, req.Password)
		if err != nil {
			return nil, err
		}
	default:
		s.lg.Warn("admin login failed: unsupported identity type",
			loggateway.StepID("admin.login_failed"))
		return nil, apierror.BadRequest("AUTH", "unsupported identity type")
	}
	// P2 (mobile): issue the JWT once — set it as the session cookie AND
	// return it in the response body. Cross-origin clients (WebView / frp)
	// cannot rely on the HttpOnly cookie, so they authenticate subsequent
	// requests via `Authorization: Bearer` and WS `?token=` using this value.
	//
	// P1-2：claims 携带 roles/clearance/tv。未迁移用户（roles 为空）按
	// access 列平移为内置角色（P0 详设 01 §1.1），P1-9 迁移脚本回填后
	// 该回退随 access 列一起退役。
	expiresAt := time.Now().Add(7 * 24 * time.Hour)
	roles := admin.Roles
	if len(roles) == 0 {
		roles = auth.LegacyRolesForAccess(admin.Access)
	}
	token, err := auth.IssueTokenForPrincipal(auth.Principal{
		UserID:       admin.ID,
		Access:       admin.Access,
		WorkspaceID:  admin.WorkspaceID,
		Roles:        roles,
		Clearance:    admin.Clearance,
		TokenVersion: admin.TokenVersion,
		// 强制改密门：置位账号的会话被限制在豁免组（改密/登出/查自身）。
		ForceReset: admin.ForceReset,
	}, expiresAt)
	if err != nil {
		s.lg.Warn("admin login: issue token failed",
			loggateway.StepID("admin.login"), loggateway.Str("method", method), loggateway.Str("admin_name", admin.Name), loggateway.Err(err))
		return nil, err
	}
	if err := auth.SetCookieWithToken(ctx, token, expiresAt); err != nil {
		s.lg.Warn("admin login: set cookie failed",
			loggateway.StepID("admin.login"), loggateway.Str("method", method), loggateway.Str("admin_name", admin.Name), loggateway.Err(err))
		return nil, err
	}
	resp := convertAdmin(admin)
	resp.Token = token
	return resp, nil
}

// Logout implements auth logout.
func (s *AdminService) Logout(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if err := s.uc.Logout(ctx, a.UserID); err != nil {
		return nil, err
	}
	// 递增 token_version 吊销已签发的 7 天 Bearer JWT 与在线 WS 连接，防止登出后旧令牌继续复用；
	// 单元测试未接 revoker 时记 Warn 降级，生产环境（app.go 必接 tvStore）执行真实吊销。
	if s.uc.HasSessionRevoker() {
		if err := s.uc.RevokeSessions(ctx, a.UserID, "logout"); err != nil {
			s.lg.Warn("admin logout: session revocation failed",
				loggateway.StepID("admin.logout"), loggateway.Int64("user_id", a.UserID), loggateway.Err(err))
			return nil, err
		}
	} else {
		s.lg.Warn("admin logout: session revoker unavailable, clearing cookie only",
			loggateway.StepID("admin.logout"), loggateway.Int64("user_id", a.UserID))
	}
	if err := auth.DeleteCookie(ctx); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// CreateAdmin implements admin creation.
func (s *AdminService) CreateAdmin(ctx context.Context, req *v1.CreateAdminRequest) (*v1.Admin, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if !a.HasAdminAccess() {
		return nil, auth.ErrForbidden
	}
	if req.GetAdmin() == nil {
		return nil, apierror.BadRequest("AUTH", "admin field is required")
	}
	if err := validatePasswordBounds(req.Admin.Password); err != nil {
		return nil, err
	}
	pwd, err := encodePassword(req.Admin.Password)
	if err != nil {
		return nil, err
	}
	adminWS := strings.TrimSpace(req.Admin.GetWorkspaceId())
	if adminWS == "" {
		adminWS = a.EffectiveWorkspaceID()
	}
	admin, err := s.uc.CreateAdmin(ctx, &biz.Admin{
		Name:        req.Admin.Name,
		Email:       req.Admin.Email,
		Password:    pwd,
		Avatar:      req.Admin.Avatar,
		Access:      req.Admin.Access,
		WorkspaceID: adminWS,
	})
	if err != nil {
		return nil, err
	}
	s.lg.Info("admin created",
		loggateway.StepID("admin.create"), loggateway.Str("operator_id", fmt.Sprintf("%d", a.UserID)), loggateway.Str("target", admin.Name))
	return convertAdmin(admin), nil
}

// UpdateAdmin implements admin update.
func (s *AdminService) UpdateAdmin(ctx context.Context, req *v1.UpdateAdminRequest) (*v1.Admin, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if !a.HasAdminAccess() {
		return nil, auth.ErrForbidden
	}
	if req.GetAdmin() == nil {
		return nil, apierror.BadRequest("AUTH", "admin field is required")
	}
	maskHasPassword := false
	if req.UpdateMask != nil {
		for _, p := range req.UpdateMask.Paths {
			if p == "password" {
				maskHasPassword = true
				break
			}
		}
	}
	var hashedPwd string
	if maskHasPassword || req.Admin.Password != "" {
		if err := validatePasswordBounds(req.Admin.Password); err != nil {
			return nil, err
		}
		var encErr error
		hashedPwd, encErr = encodePassword(req.Admin.Password)
		if encErr != nil {
			return nil, encErr
		}
	}
	// Call biz layer directly to bypass the redundant permission check in
	// s.GetAdmin (UpdateAdmin already verified HasAdminAccess above).
	bizAdmin, err := s.uc.GetAdmin(ctx, req.Admin.Id)
	if err != nil {
		return nil, err
	}
	admin := convertAdmin(bizAdmin)
	fieldmask.Update(req.UpdateMask, admin, req.Admin)
	if admin.Password != "" {
		admin.Password = hashedPwd
	}
	// 强制改密门:fieldmask 显式把 force_reset 置 true(管理员重置一次性口令)
	// 时,先吊销目标全部会话再落库——顺序与 ChangePassword 一致(先吊销后变更):
	// 置位失败用户只是被登出,不会出现"标记已置位但旧会话(fr=false claim)
	// 继续活着"的安全窗口。吊销不可用时不落库(fail-closed,安全场景不许静默)。
	if admin.ForceReset && !bizAdmin.ForceReset {
		if err := s.uc.RevokeSessions(ctx, bizAdmin.ID, "force_reset_set"); err != nil {
			return nil, err
		}
	}
	updated, err := s.uc.UpdateAdmin(ctx, &biz.Admin{
		ID:        admin.Id,
		Name:      admin.Name,
		Email:     admin.Email,
		Password:  admin.Password,
		Avatar:    admin.Avatar,
		Access:    admin.Access,
		Roles:     bizAdmin.Roles,
		Clearance: bizAdmin.Clearance,
		Dept:      bizAdmin.Dept,
		Status:    bizAdmin.Status,
		// fieldmask 未触及 force_reset 时保持已加载原值(管理台编辑不清标记);
		// 触及即按请求值(置位路径已在上方先吊销会话)。
		ForceReset: admin.ForceReset,
	})
	if err != nil {
		return nil, err
	}
	s.lg.Info("admin updated",
		loggateway.StepID("admin.update"), loggateway.Str("operator_id", fmt.Sprintf("%d", a.UserID)), loggateway.Str("target", admin.Name))
	return convertAdmin(updated), nil
}

// DeleteAdmin implements admin deletion.
func (s *AdminService) DeleteAdmin(ctx context.Context, req *v1.DeleteAdminRequest) (*emptypb.Empty, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if !a.HasAdminAccess() {
		return nil, auth.ErrForbidden
	}
	if err := s.uc.DeleteAdmin(ctx, req.Id); err != nil {
		return nil, err
	}
	s.lg.Info("admin deleted",
		loggateway.StepID("admin.delete"), loggateway.Str("operator_id", fmt.Sprintf("%d", a.UserID)), loggateway.Str("target_id", fmt.Sprintf("%d", req.Id)))
	return &emptypb.Empty{}, nil
}

// GetAdmin implements admin retrieval.
func (s *AdminService) GetAdmin(ctx context.Context, req *v1.GetAdminRequest) (*v1.Admin, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if !a.HasAdminAccess() {
		return nil, auth.ErrForbidden
	}
	admin, err := s.uc.GetAdmin(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return convertAdmin(admin), nil
}

// GetMenus implements P1-7 菜单下发：返回按调用者权限裁剪后的侧栏目录。
// 目录内容来自 biz.NavigationCatalog（与 web/src/config/sideNav.ts 由漂移测试
// 对齐）；这里只做「主体 → 可见性」的投影与 proto 转换。
func (s *AdminService) GetMenus(ctx context.Context, _ *emptypb.Empty) (*v1.MenusReply, error) {
	a, ok := auth.FromContext(ctx)
	if !ok || a == nil {
		return nil, auth.ErrUnauthorized
	}
	groups := biz.FilterMenuGroups(biz.NavigationCatalog(), a.HasPermission)
	reply := &v1.MenusReply{
		Groups:      make([]*v1.MenuGroup, 0, len(groups)),
		Permissions: auth.PermissionsFor(a),
		Roles:       append([]string(nil), a.Roles...),
	}
	for _, g := range groups {
		group := &v1.MenuGroup{Key: g.Key, LabelKey: g.LabelKey, Items: make([]*v1.MenuItem, 0, len(g.Items))}
		for _, it := range g.Items {
			group.Items = append(group.Items, convertMenuItem(it))
		}
		reply.Groups = append(reply.Groups, group)
	}
	return reply, nil
}

func convertMenuItem(it biz.MenuEntry) *v1.MenuItem {
	item := &v1.MenuItem{
		Key:        it.Key,
		Path:       it.Path,
		LabelKey:   it.LabelKey,
		Icon:       it.Icon,
		Exact:      it.Exact,
		Permission: it.Permission,
	}
	if len(it.Children) > 0 {
		item.Children = make([]*v1.MenuItem, 0, len(it.Children))
		for _, c := range it.Children {
			item.Children = append(item.Children, convertMenuItem(c))
		}
	}
	return item
}

// ChangePassword implements P1-8 自助改密。成功即吊销调用者全部会话（tv 递增），
// 因此客户端必须清理登录态并跳转登录页——本次响应的 cookie 已不再有效。
func (s *AdminService) ChangePassword(ctx context.Context, req *v1.ChangePasswordRequest) (*emptypb.Empty, error) {
	a, ok := auth.FromContext(ctx)
	if !ok || a == nil {
		return nil, auth.ErrUnauthorized
	}
	if err := s.uc.ChangePassword(ctx, a.UserID, req.GetOldPassword(), req.GetNewPassword()); err != nil {
		return nil, err
	}
	if err := auth.DeleteCookie(ctx); err != nil {
		// 会话已在服务端吊销；清 cookie 失败只影响本响应，不改变安全结论。
		s.lg.Warn("admin change password: clear cookie failed",
			loggateway.StepID("admin.change_password"), loggateway.Err(err))
	}
	return &emptypb.Empty{}, nil
}

// ListAdmins implements admin listing with filtering, ordering, and pagination.
func (s *AdminService) ListAdmins(ctx context.Context, req *v1.ListAdminsRequest) (*v1.AdminSet, error) {
	a, ok := auth.FromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if !a.HasAdminAccess() {
		return nil, auth.ErrForbidden
	}
	declarations, err := filtering.NewDeclarations(
		filtering.DeclareStandardFunctions(),
		filtering.DeclareIdent("name", filtering.TypeString),
		filtering.DeclareIdent("email", filtering.TypeString),
		filtering.DeclareIdent("phone", filtering.TypeString),
		filtering.DeclareIdent("create_time", filtering.TypeTimestamp),
	)
	if err != nil {
		return nil, err
	}
	filter, err := filtering.ParseFilter(req, declarations)
	if err != nil {
		return nil, err
	}
	pageToken, err := pagination.ParsePageToken(req)
	if err != nil {
		return nil, err
	}
	orderBy, err := ordering.ParseOrderBy(req)
	if err != nil {
		return nil, err
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	admins, err := s.uc.ListAdmins(ctx,
		biz.ListFilter(filter),
		biz.ListOrderBy(orderBy),
		biz.ListLimit(int(req.PageSize)),
		biz.ListOffset(int(pageToken.Offset)),
	)
	if err != nil {
		return nil, err
	}
	adminSet := &v1.AdminSet{
		Admins: make([]*v1.Admin, 0, len(admins)),
	}
	if len(admins) >= int(req.PageSize) {
		adminSet.NextPageToken = pageToken.Next(req).String()
	}
	for _, admin := range admins {
		adminSet.Admins = append(adminSet.Admins, convertAdmin(admin))
	}
	return adminSet, nil
}
