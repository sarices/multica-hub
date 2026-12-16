package version

// release describes one known Multica release and the exact set of migrations
// that its schema_migrations table contains.
//
// Multica records every applied migration name in schema_migrations and never
// rewrites the set for a published tag, so (count, SHA-256 of the sorted
// migration names) is an unambiguous fingerprint of the installed release.
type release struct {
	version    string
	supported  bool
	migrations int
	digest     string
	latest     string
}

// catalog lists the releases this Hub recognizes. Only supported releases may
// be attached; older recognized releases are kept so the version gate can name
// them precisely instead of reporting a generic unknown schema.
//
// Fingerprints were computed from the server/migrations/*.up.sql files of
// github.com/multica-ai/multica at each release tag.
var catalog = []release{
	{
		version:    "v0.16.0",
		supported:  true,
		migrations: 855,
		digest:     "71cfa76d594eeb34e43a6212e8df077ab26181c821f86bcd407799a8eda667ac",
		latest:     "831_cli_login_code_consumed_idx",
	},
	{
		version:    "v0.15.1",
		supported:  false,
		migrations: 842,
		digest:     "460eb64c6e40bfaf80e0a1f452af6b765449957525363d4b7afe4d93f9c8aeb6",
		latest:     "818_lark_app_connection_auth_version",
	},
	{
		version:    "v0.15.0",
		supported:  false,
		migrations: 837,
		digest:     "463338b47d225599986abd665a8f48a3b66caa1d9878e3ecb97e4bd208f590ed",
		latest:     "813_mcp_call_log_user_idx",
	},
	{
		version:    "v0.14.3",
		supported:  false,
		migrations: 812,
		digest:     "bd538039b07c1f26113d8339899e96726ff20e293fa6d3757f621e17fbcb465f",
		latest:     "788_issue_notify_cursor_workspace_idx",
	},
	{
		version:    "v0.14.2",
		supported:  false,
		migrations: 809,
		digest:     "d1fc1d4c044ee5f951cfb101b41c0ca2e0a64a7b5e9ba4e70b1acc85e61f5fb9",
		latest:     "785_project_folder_drop_workspace_name_idx",
	},
	{
		version:    "v0.14.1",
		supported:  false,
		migrations: 802,
		digest:     "974455e00c1025dc05d70154f6f50ae512a9f24a8d29b5bfd15c9b7598489753",
		latest:     "778_chat_pinned_agent_user_idx",
	},
	{
		version:    "v0.14.0",
		supported:  false,
		migrations: 786,
		digest:     "372f450e556683aaee8fd3be9491d362ef0064a54c5e7a691edb111f57a4dfbf",
		latest:     "762_issue_blocker_stage_covers_manual",
	},
}

// SupportedVersions returns the Multica releases this Hub accepts.
func SupportedVersions() []string {
	supported := make([]string, 0, len(catalog))
	for _, rel := range catalog {
		if rel.supported {
			supported = append(supported, rel.version)
		}
	}
	return supported
}
