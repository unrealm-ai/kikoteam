package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type wechatAccountManagementTx interface {
	ImportWechatAccount(context.Context, string, WechatAccount) (WechatAccount, error)
	UpdateWechatNameIfCurrent(context.Context, string, string, string, string) (WechatAccount, error)
}

// ImportPrivateWechatAccount makes an employee's existing verified private
// connection selectable. It does not change the old package or source.
func (s *PluginService) ImportPrivateWechatAccount(ctx context.Context, w, employee, actor, version string) (WechatAccount, error) {
	var out WechatAccount
	if !ValidWorkspaceSubject(version) {
		return out, Fail("invalid_plugin_version", 400, "公众号连接版本无效")
	}
	plugin := CatalogID("plugin", WechatDraftKey)
	err := s.withWechatEmployee(ctx, w, employee, actor, func(t PluginTx, accountTx wechatAccountTx) error {
		m, ok := accountTx.(wechatAccountManagementTx)
		if !ok {
			return Fail("wechat_accounts_unavailable", 503, "公众号账号暂不可用")
		}
		old, err := privateWechatConnection(ctx, t, employee, plugin, version)
		if err != nil {
			return err
		}
		raw, err := s.accountSecret(w, old, nil)
		if err != nil {
			return err
		}
		var in WechatAccountInput
		if json.Unmarshal([]byte(raw), &in) != nil || !wechatBindingSecret.MatchString(in.AppSecret) {
			return Fail("wechat_legacy_unavailable", 409, "旧账号凭据不可用，请重新绑定")
		}
		in.AppID = strings.ToLower(strings.TrimSpace(in.AppID))
		if !wechatBindingAppID.MatchString(in.AppID) {
			return Fail("wechat_legacy_unavailable", 409, "旧账号 AppID 无效，请重新绑定")
		}
		name := safeWechatName(old.Name)
		if name == "" {
			name = in.AppID
		}
		account := WechatAccount{ID: NewID(), AppID: in.AppID, Name: name, VersionID: version}
		account.Credential, err = s.encryptAccount(w, PluginAccount{ID: account.ID, PluginID: plugin}, raw)
		if err != nil {
			return err
		}
		out, err = m.ImportWechatAccount(ctx, employee, account)
		return err
	})
	return out, err
}

func privateWechatConnection(ctx context.Context, t PluginTx, employee, plugin, version string) (PluginAccount, error) {
	source, err := t.Source(ctx, employee, plugin)
	if err != nil {
		return PluginAccount{}, err
	}
	if source.Source != "agent" {
		return PluginAccount{}, Fail("wechat_legacy_not_private", 409, "旧版连接不是此员工独享，请为此员工重新绑定")
	}
	old, err := t.Account(ctx, employee, plugin, version)
	if errors.Is(err, ErrWorkspaceMissing) || err == nil && (!old.Enabled || !old.Validated || old.AuthMethod != "api_key") {
		return PluginAccount{}, Fail("wechat_legacy_unavailable", 409, "旧账号不可用，请重新绑定")
	}
	return old, err
}

// RefreshWechatAccountName is an explicit overwrite of the display label only.
func (s *PluginService) RefreshWechatAccountName(ctx context.Context, w, employee, actor, id string) (WechatAccount, error) {
	var account WechatAccount
	if !ValidWorkspaceSubject(id) {
		return account, Fail("invalid_wechat_account", 400, "公众号账号无效")
	}
	plugin := CatalogID("plugin", WechatDraftKey)
	var p Plugin
	err := s.withWechatEmployee(ctx, w, employee, actor, func(t PluginTx, store wechatAccountTx) error {
		var err error
		p, err = t.Get(ctx, plugin)
		if err != nil {
			return err
		}
		if !p.Enabled {
			return Fail("plugin_unavailable", 409, "公众号插件已停用")
		}
		account, err = store.WechatAccount(ctx, employee, id)
		return err
	})
	if err != nil {
		return WechatAccount{}, err
	}
	raw, err := s.accountSecret(w, PluginAccount{ID: id, PluginID: plugin, Credential: account.Credential}, nil)
	if err != nil {
		return WechatAccount{}, err
	}
	name, err := s.verifyWechatName(ctx, p, raw, "")
	if err != nil {
		return WechatAccount{}, err
	}
	if name == "" {
		return WechatAccount{}, Fail("wechat_profile_unavailable", 422, "微信本次没有返回名称，原名称未更改")
	}
	var out WechatAccount
	err = s.withWechatEmployee(ctx, w, employee, actor, func(_ PluginTx, t wechatAccountTx) error {
		m, ok := t.(wechatAccountManagementTx)
		if !ok {
			return Fail("wechat_accounts_unavailable", 503, "公众号账号暂不可用")
		}
		var err error
		out, err = m.UpdateWechatNameIfCurrent(ctx, employee, id, account.Name, name)
		return err
	})
	return out, err
}
