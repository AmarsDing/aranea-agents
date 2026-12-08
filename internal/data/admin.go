package data

import (
	"context"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/ent"
	entadmin "aranea-agents/internal/data/ent/admin"
	"github.com/go-kratos/aip-go/ents"
)

func convertAdmin(po *ent.Admin) *biz.Admin {
	return &biz.Admin{
		ID:           po.ID,
		Name:         po.Name,
		Email:        po.Email,
		Avatar:       po.Avatar,
		Access:       po.Access,
		Password:     po.Password,
		WorkspaceID:  po.WorkspaceID,
		Roles:        po.Roles,
		Clearance:    po.Clearance,
		Dept:         po.Dept,
		Status:       string(po.Status),
		ForceReset:   po.ForceReset,
		TokenVersion: po.TokenVersion,
		CreateTime:   po.CreateTime,
		UpdateTime:   po.UpdateTime,
	}
}

type adminRepo struct {
	data *Data
}

var _ biz.AdminRepo = (*adminRepo)(nil)

// NewAdminRepo creates a new AdminRepo instance.
func NewAdminRepo(data *Data) biz.AdminRepo {
	return &adminRepo{
		data: data,
	}
}

// NewAdminReader returns a narrow AdminReader from the composite repo.
func NewAdminReader(data *Data) biz.AdminReader {
	return NewAdminRepo(data)
}

// NewAdminWriter returns a narrow AdminWriter from the composite repo.
func NewAdminWriter(data *Data) biz.AdminWriter {
	return NewAdminRepo(data)
}

func (r *adminRepo) FindByID(ctx context.Context, id int64) (*biz.Admin, error) {
	po, err := r.data.RW().Read(ctx).Admin.Get(ctx, id)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, biz.ErrAdminNotFound
		}
		return nil, entErrToBizErr(err, "ADMIN")
	}
	return convertAdmin(po), nil
}

func (r *adminRepo) FindByName(ctx context.Context, name string) (*biz.Admin, error) {
	po, err := r.data.RW().Read(ctx).Admin.Query().Where(entadmin.NameEQ(name)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, biz.ErrAdminNotFound
		}
		return nil, entErrToBizErr(err, "ADMIN")
	}
	return convertAdmin(po), nil
}

func (r *adminRepo) FindByEmail(ctx context.Context, email string) (*biz.Admin, error) {
	po, err := r.data.RW().Read(ctx).Admin.Query().Where(entadmin.EmailEQ(email)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, biz.ErrAdminNotFound
		}
		return nil, entErrToBizErr(err, "ADMIN")
	}
	return convertAdmin(po), nil
}

func (r *adminRepo) ListAdmins(ctx context.Context, opts ...biz.ListOption) ([]*biz.Admin, error) {
	o := biz.ListOptions{Limit: 20}
	for _, opt := range opts {
		opt(&o)
	}
	pos, err := r.data.RW().Read(ctx).Admin.Query().
		Where(ents.ApplyFilter(o.Filter)).
		Order(ents.ApplyOrderBy(o.OrderBy)).
		Offset(o.Offset).
		Limit(o.Limit).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "ADMIN")
	}
	var admins []*biz.Admin
	for _, po := range pos {
		admins = append(admins, convertAdmin(po))
	}
	return admins, nil
}

func (r *adminRepo) CreateAdmin(ctx context.Context, admin *biz.Admin) (*biz.Admin, error) {
	ws := strings.TrimSpace(admin.WorkspaceID)
	if ws == "" {
		ws = "default"
	}
	create := r.data.RW().Write(ctx).Admin.Create().
		SetName(admin.Name).
		SetEmail(admin.Email).
		SetAvatar(admin.Avatar).
		SetAccess(admin.Access).
		SetPassword(admin.Password).
		SetWorkspaceID(ws).
		SetCreateTime(time.Now()).
		SetUpdateTime(time.Now())
	// P1 权限底座字段：仅在显式提供时写入，其余交给 ent 默认值
	// （roles=[]、clearance=1、status=active、token_version=0）。
	if admin.Roles != nil {
		create.SetRoles(admin.Roles)
	}
	if admin.Clearance >= 1 {
		create.SetClearance(admin.Clearance)
	}
	if admin.Dept != "" {
		create.SetDept(admin.Dept)
	}
	if admin.Status != "" {
		create.SetStatus(entadmin.Status(admin.Status))
	}
	if admin.ForceReset {
		create.SetForceReset(true)
	}
	po, err := create.Save(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "ADMIN")
	}
	return convertAdmin(po), nil
}

func (r *adminRepo) UpdateAdmin(ctx context.Context, admin *biz.Admin) (*biz.Admin, error) {
	update := r.data.RW().Write(ctx).Admin.UpdateOneID(admin.ID).
		SetName(admin.Name).
		SetEmail(admin.Email).
		SetAccess(admin.Access).
		SetAvatar(admin.Avatar).
		SetUpdateTime(time.Now())
	// Only update the password if it's not empty
	if admin.Password != "" {
		update.SetPassword(admin.Password)
	}
	// Persist RBAC / security attributes when supplied (matching CreateAdmin
	// zero-value semantics so partial callers do not fail Ent Range/Enum checks
	// or silently erase unset fields).
	if admin.Roles != nil {
		update.SetRoles(admin.Roles)
	}
	if admin.Clearance != 0 {
		update.SetClearance(admin.Clearance)
	}
	if admin.Dept != "" {
		update.SetDept(admin.Dept)
	}
	if admin.Status != "" {
		update.SetStatus(entadmin.Status(admin.Status))
	}
	// force_reset 必须持久化:ChangePassword 的清标记与 UpdateAdmin 的置位都
	// 经此路径(此前只更新内存字段不落库,改密后标记永不清除——强制改密门
	// 会把用户钉死在改密页)。调用方必须传入期望的全量值(service 层从已加载
	// 记录构造,未被 fieldmask 触及即保持原值)。
	update.SetForceReset(admin.ForceReset)
	po, err := update.Save(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "ADMIN")
	}
	return convertAdmin(po), nil
}

func (r *adminRepo) DeleteAdmin(ctx context.Context, id int64) error {
	return entErrToBizErr(r.data.RW().Write(ctx).Admin.DeleteOneID(id).Exec(ctx), "ADMIN")
}
