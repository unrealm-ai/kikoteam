package service

import "context"

func (s *PluginService) Definition(ctx context.Context, w, actor, id, version string) (Plugin, error) {
	var out Plugin
	err := s.Store.WithWorkspace(ctx, w, func(t PluginTx) error {
		if err := pluginAuthorize(ctx, t, actor, false); err != nil {
			return err
		}
		var err error
		out, err = t.GetVersion(ctx, id, version)
		return err
	})
	return out, err
}

// Resolve credentials under the same connection lock as OAuth refresh. Only
// descriptions of discovered tools leave this method.
func (s *PluginService) CheckConnection(ctx context.Context, w, actor, employee, plugin, version string) ([]MCPTool, error) {
	baseline, err := s.GetAccount(ctx, w, actor, employee, plugin, version)
	if err != nil {
		return nil, err
	}
	if !baseline.Enabled || baseline.ID == "" {
		return nil, Fail("plugin_connection_required", 409, "请先配置插件连接")
	}
	var def Plugin
	var secret string
	err = s.Store.WithConnection(ctx, w, baseline.ID, func(t PluginTx) error {
		if e := AuthorizeEmployee(ctx, t, actor, employee); e != nil {
			return e
		}
		account, e := t.ManagedAccount(ctx, employee, plugin, version)
		if e != nil {
			return e
		}
		if account.ID != baseline.ID || account.Version != baseline.Version || !account.Enabled {
			return Fail("plugin_version_conflict", 409, "连接已变更，请重新读取")
		}
		def, e = t.GetVersion(ctx, plugin, account.PluginVersionID)
		if e != nil {
			return e
		}
		if !def.Enabled {
			return Fail("plugin_unavailable", 409, "插件已停用")
		}
		def, e = def.forAuthMethod(account.AuthMethod)
		if e != nil {
			return e
		}
		secret, e = s.accessToken(ctx, t, w, def, account)
		return e
	})
	if err != nil {
		return nil, err
	}
	tools, err := s.probeAccount(ctx, def, secret)
	if err != nil {
		return nil, err
	}
	latest, err := s.GetAccount(ctx, w, actor, employee, plugin, version)
	if err != nil {
		return nil, err
	}
	if latest.ID != baseline.ID || latest.Version != baseline.Version || !latest.Enabled {
		return nil, Fail("plugin_version_conflict", 409, "探测期间连接已更新")
	}
	return tools, nil
}
