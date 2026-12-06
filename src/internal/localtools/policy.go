package localtools

// toolAllowed is the execution boundary as well as the advertisement policy.
// Trusted settings operations use their own APIs and authorization checks.
func (s *Session) toolAllowed(name string) bool {
	switch name {
	case "get_current_datetime":
		return true
	case "read_web_page":
		return !s.DisableWeb
	case "web_search":
		return !s.DisableWeb && s.BraveKey != ""
	case "list_files", "read_file", "search_files", "search_conversations", "search_memory", "read_memory", "list_skills", "read_skill", "run_python":
		return !s.DisableFiles
	case "create_article":
		return !s.DisableFiles && s.ArticleWriter != nil
	case "write_file", "delete_file", "write_memory", "delete_memory", "create_skill", "update_skill":
		return !s.DisableFiles && s.AllowChanges && !s.Protected
	default:
		return false
	}
}
