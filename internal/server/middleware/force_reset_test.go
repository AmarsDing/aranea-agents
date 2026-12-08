package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminv1 "aranea-agents/api/kratos/admin/v1"
	servermw "aranea-agents/internal/server/middleware"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestForceResetGate(t *testing.T) {
	mw := servermw.ForceResetGate(loggateway.NewNoop())
	run := func(ctx context.Context) (err error, called bool) {
		handler := func(context.Context, interface{}) (interface{}, error) {
			called = true
			return "ok", nil
		}
		_, err = mw(handler)(ctx, nil)
		return err, called
	}

	forceResetUser := &auth.Auth{UserID: 9, Access: "user", Roles: []string{"user"}, ForceReset: true}
	normalUser := &auth.Auth{UserID: 10, Access: "user", Roles: []string{"user"}}

	t.Run("无Auth放行_认证归auth中间件", func(t *testing.T) {
		err, called := run(grpcCtxWithOperation("/kratos.admin.v1.AdminService/ListAdmins"))
		if err != nil || !called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})

	t.Run("未置位放行", func(t *testing.T) {
		ctx := auth.NewContext(grpcCtxWithOperation("/kratos.admin.v1.AdminService/ListAdmins"), normalUser)
		err, called := run(ctx)
		if err != nil || !called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})

	t.Run("置位_豁免组rpc放行_gRPC键", func(t *testing.T) {
		for _, op := range []string{
			"/kratos.admin.v1.AdminService/Current",
			"/kratos.admin.v1.AdminService/Logout",
			"/kratos.admin.v1.AdminService/ChangePassword",
		} {
			ctx := auth.NewContext(grpcCtxWithOperation(op), forceResetUser)
			err, called := run(ctx)
			if err != nil || !called {
				t.Fatalf("%s: err=%v called=%v", op, err, called)
			}
		}
	})

	t.Run("置位_豁免组rpc放行_HTTP键", func(t *testing.T) {
		for _, tc := range [][2]string{
			{"GET", "/v1/admins/current"},
			{"POST", "/v1/admins/logout"},
			{"POST", "/v1/users/change-password"},
		} {
			ctx := auth.NewContext(httpCtxWithRoute(tc[0], tc[1]), forceResetUser)
			err, called := run(ctx)
			if err != nil || !called {
				t.Fatalf("%s %s: err=%v called=%v", tc[0], tc[1], err, called)
			}
		}
	})

	t.Run("置位_非豁免rpc一律403", func(t *testing.T) {
		for _, op := range []string{
			"/kratos.admin.v1.AdminService/ListAdmins",
			"/kratos.admin.v1.AdminService/GetMenus",
			"/kratos.ceoboard.v1.CeoboardService/GetOverview",
		} {
			ctx := auth.NewContext(grpcCtxWithOperation(op), forceResetUser)
			err, called := run(ctx)
			if called {
				t.Fatalf("%s: 不应触达 handler", op)
			}
			ae, ok := apierror.From(err)
			if !ok || ae.Code != apierror.CodeForbidden || ae.Domain != "AUTH" {
				t.Fatalf("%s: 期望 AUTH/FORBIDDEN,实际 %v", op, err)
			}
		}
	})

	t.Run("置位_HTTP非豁免一律403", func(t *testing.T) {
		ctx := auth.NewContext(httpCtxWithRoute("GET", "/v1/auth/menus"), forceResetUser)
		err, called := run(ctx)
		if called {
			t.Fatal("不应触达 handler")
		}
		ae, ok := apierror.From(err)
		if !ok || ae.Code != apierror.CodeForbidden {
			t.Fatalf("期望 FORBIDDEN,实际 %v", err)
		}
	})

	t.Run("置位_方法不同的同路径不算豁免", func(t *testing.T) {
		// GET /v1/admins/current 豁免;POST 同路径(若存在)不豁免。
		ctx := auth.NewContext(httpCtxWithRoute("POST", "/v1/admins/current"), forceResetUser)
		err, called := run(ctx)
		if called || err == nil {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})

	t.Run("置位_HTTP面operation为gRPC全方法_豁免组放行", func(t *testing.T) {
		// Kratos v2.9.2 proto-generated HTTP routes expose gRPC full method via
		// tr.Operation() while also carrying an *http.Request in context.
		for _, tc := range [][2]string{
			{http.MethodPost, adminv1.OperationAdminServiceChangePassword},
			{http.MethodGet, adminv1.OperationAdminServiceCurrent},
			{http.MethodPost, adminv1.OperationAdminServiceLogout},
		} {
			ctx := auth.NewContext(httpCtxWithRoute(tc[0], tc[1]), forceResetUser)
			err, called := run(ctx)
			if err != nil || !called {
				t.Fatalf("%s %s: err=%v called=%v", tc[0], tc[1], err, called)
			}
		}
	})

	t.Run("置位_HTTP面operation为gRPC全方法_非豁免403", func(t *testing.T) {
		ctx := auth.NewContext(httpCtxWithRoute(http.MethodGet, adminv1.OperationAdminServiceListAdmins), forceResetUser)
		err, called := run(ctx)
		if called {
			t.Fatal("non-exempt proto HTTP route must not reach handler")
		}
		assertAuthForbidden(t, err)
	})
}

type forceResetStubAdminServer struct {
	adminv1.UnimplementedAdminServiceServer
}

func (forceResetStubAdminServer) ChangePassword(context.Context, *adminv1.ChangePasswordRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (forceResetStubAdminServer) Current(context.Context, *emptypb.Empty) (*adminv1.Admin, error) {
	return &adminv1.Admin{Id: 9, Name: "reset-user", ForceReset: true}, nil
}

func (forceResetStubAdminServer) Logout(context.Context, *emptypb.Empty) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (forceResetStubAdminServer) ListAdmins(context.Context, *adminv1.ListAdminsRequest) (*adminv1.AdminSet, error) {
	return &adminv1.AdminSet{}, nil
}

func (forceResetStubAdminServer) GetMenus(context.Context, *emptypb.Empty) (*adminv1.MenusReply, error) {
	return &adminv1.MenusReply{}, nil
}

// TestForceResetGate_RealKratosHTTPServer verifies end-to-end against a real
// Kratos HTTP server with proto-generated AdminService routes so tr.Operation()
// and http.RequestFromServerContext() behave identically to production.
func TestForceResetGate_RealKratosHTTPServer(t *testing.T) {
	forceResetUser := &auth.Auth{UserID: 9, Access: "admin", Roles: []string{"superadmin"}, ForceReset: true}
	injectAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), forceResetUser)))
		})
	}

	srv := kratoshttp.NewServer(
		kratoshttp.Filter(injectAuth),
		kratoshttp.Middleware(
			servermw.APIToKratos(),
			servermw.ForceResetGate(loggateway.NewNoop()),
		),
	)
	adminv1.RegisterAdminServiceHTTPServer(srv, forceResetStubAdminServer{})

	exemptCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/v1/users/change-password", `{"oldPassword":"old","newPassword":"new-password-1"}`},
		{http.MethodGet, "/v1/admins/current", ""},
		{http.MethodPost, "/v1/admins/logout", `{}`},
	}
	for _, tc := range exemptCases {
		t.Run("exempt_"+tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s: status=%d body=%s, want 200", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		})
	}

	blockedCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/admins/list"},
		{http.MethodGet, "/v1/auth/menus"},
	}
	for _, tc := range blockedCases {
		t.Run("blocked_"+tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s: status=%d body=%s, want 403", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), servermw.ForceResetMessage) {
				t.Fatalf("%s %s: body=%s, want %q", tc.method, tc.path, rec.Body.String(), servermw.ForceResetMessage)
			}
		})
	}
}

func TestForceResetHTTPFilter_BlocksCustomRoutesAndAllowsExempt(t *testing.T) {
	forceResetUser := &auth.Auth{UserID: 9, Access: "admin", Roles: []string{"superadmin"}, ForceReset: true}
	normalUser := &auth.Auth{UserID: 10, Access: "admin", Roles: []string{"superadmin"}, ForceReset: false}

	handlerCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
		w.WriteHeader(http.StatusOK)
	})
	filtered := servermw.ForceResetHTTPFilter(loggateway.NewNoop())(next)

	blockedCustom := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/diagnostics"},
		{http.MethodGet, "/v1/knowledge/local-dirs"},
		{http.MethodPost, "/v1/knowledge/local-dirs"},
		{http.MethodGet, "/v1/admins/current/../diagnostics"},
		{http.MethodPost, "/v1/admins/current"},
	}
	for _, tc := range blockedCustom {
		t.Run("blocked_"+tc.method+"_"+tc.path, func(t *testing.T) {
			handlerCalled = false
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req = req.WithContext(auth.NewContext(req.Context(), forceResetUser))
			rec := httptest.NewRecorder()
			filtered.ServeHTTP(rec, req)
			if handlerCalled {
				t.Fatalf("%s %s: custom route must not reach handler when force_reset=true", tc.method, tc.path)
			}
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s: status=%d body=%s, want 403", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), servermw.ForceResetMessage) {
				t.Fatalf("%s %s: body=%s, want %q", tc.method, tc.path, rec.Body.String(), servermw.ForceResetMessage)
			}
		})
	}

	allowed := []struct {
		name   string
		method string
		path   string
		user   *auth.Auth
	}{
		{"exempt_change_password", http.MethodPost, "/v1/users/change-password", forceResetUser},
		{"exempt_current", http.MethodGet, "/v1/admins/current", forceResetUser},
		{"exempt_logout", http.MethodPost, "/v1/admins/logout", forceResetUser},
		{"unauthenticated_passthrough", http.MethodGet, "/healthz", nil},
		{"normal_user_custom_route", http.MethodGet, "/api/v1/admin/diagnostics", normalUser},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			handlerCalled = false
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.user != nil {
				req = req.WithContext(auth.NewContext(req.Context(), tc.user))
			}
			rec := httptest.NewRecorder()
			filtered.ServeHTTP(rec, req)
			if !handlerCalled || rec.Code != http.StatusOK {
				t.Fatalf("%s: called=%v status=%d body=%s, want 200", tc.name, handlerCalled, rec.Code, rec.Body.String())
			}
		})
	}
}
