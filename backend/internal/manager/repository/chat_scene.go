package repository

// Read names from the already authorized conversation in HarnessConfig. The
// private counterpart is the stored owner, not an actor chosen from input;
// group lookups never consult speakers. Provider group names are scoped by the
// binding's current identity to prevent cross-tenant or stale-candidate labels.
const chatSceneName = `COALESCE(LEFT(CASE
 WHEN s.mode<>'chat' THEN ''
 WHEN c.web_group_id IS NOT NULL THEN
   (SELECT g.title FROM platform_web_groups g WHERE g.id=c.web_group_id AND g.workspace_id=c.workspace_id)
 WHEN c.channel_chat_type='group' THEN
   (SELECT COALESCE(NULLIF(NULLIF(BTRIM(v.display_name),''),c.external_chat_id),
                     NULLIF(NULLIF(BTRIM(o.display_name),''),c.external_chat_id))
    FROM platform_channel_bindings b
    LEFT JOIN platform_channel_group_candidates v ON v.binding_id=b.id AND v.identity_epoch=b.identity_epoch
      AND v.external_tenant_id=b.external_tenant_id AND v.external_chat_id=c.external_chat_id
      AND v.connection_generation=b.connection_generation AND v.config_revision=b.config_revision AND v.expires_at>now()
    LEFT JOIN platform_channel_observed_chats o ON o.binding_id=b.id AND o.identity_epoch=b.identity_epoch
      AND o.external_tenant_id=b.external_tenant_id AND o.external_chat_id=c.external_chat_id
    WHERE b.id=c.channel_binding_id AND b.workspace_id=c.workspace_id AND b.enabled
      AND b.identity_epoch=c.channel_identity_epoch AND b.external_tenant_id=c.channel_tenant_id)
 WHEN c.web_user_id IS NOT NULL THEN
   (SELECT u.name FROM platform_accounts u WHERE u.id=c.web_user_id)
 WHEN c.channel_chat_type='direct' THEN
   (SELECT NULLIF(BTRIM(CASE
     WHEN b.provider='wecom' THEN (
       SELECT wc.display_name FROM platform_wecom_identity_mappings wm
       JOIN platform_wecom_contacts wc ON wc.binding_id=wm.binding_id AND wc.identity_epoch=wm.identity_epoch
         AND wc.connection_generation=wm.connection_generation AND wc.search_user_id=wm.search_user_id
       WHERE wm.binding_id=b.id AND wm.identity_epoch=b.identity_epoch AND wm.connection_generation=b.connection_generation
         AND wm.callback_user_id=p.external_user_id AND b.identity_verified_generation=b.connection_generation)
     ELSE platform_channel_directory_display_name(b.id,b.identity_epoch,b.external_tenant_id,p.external_user_id)
     END),p.external_user_id)
    FROM manager_channel_principals p JOIN platform_channel_bindings b ON b.id=p.binding_id
    WHERE p.id=c.channel_created_by AND p.workspace_id=c.workspace_id AND p.identity_epoch=c.channel_identity_epoch
      AND p.external_tenant_id=c.channel_tenant_id AND b.id=c.channel_binding_id AND b.workspace_id=c.workspace_id AND b.enabled
      AND b.identity_epoch=c.channel_identity_epoch AND b.external_tenant_id=c.channel_tenant_id)
 END,160),'')`
