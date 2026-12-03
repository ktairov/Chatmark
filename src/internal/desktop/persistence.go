package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"chatmark/internal/localtools"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

func loadApp(root string) (*app, error) {
	a := &app{drafts: map[string]composerDraft{}, catalogs: map[string][]provider.Model{}, status: "Choose a workspace to begin", preferences: settings.Defaults()}
	path, err := settings.ConfigPath()
	if err != nil {
		return nil, err
	}
	a.configPath = path
	prefs, configErr := settings.Load(path)
	if configErr == nil {
		a.preferences = prefs
	}
	a.state, err = settings.LoadState(filepath.Join(filepath.Dir(path), "native-state.json"))
	a.sidebarWidth, a.sidebarHidden = a.state.SidebarWidth, a.state.SidebarHidden
	if err != nil {
		a.state.Workspaces = nil
	}
	stateErr := err
	a.selectProvider(settings.Value(a.preferences.DefaultProvider))
	if root == "" {
		root = a.state.Workspace
	}
	if root == "" {
		root = a.preferences.WorkspaceRoot
	}
	if root != "" {
		s, entries, file, loadErr := loadWorkspace(root, a.state.Workspaces)
		if s != nil {
			a.store, a.file = s, file
			a.setEntries(entries)
			a.folders, _ = s.Folders()
			if file != nil {
				a.showArchive = file.Document.Meta.Archived
				if !a.showArchive {
					a.activeFolder = folderFor(file.Path)
				}
			}
			a.restoreSelection()
		} else {
			a.recovery.path = root
		}
		err = loadErr
		if err == nil {
			a.status = "Workspace opened"
		}
	}
	if value := os.Getenv("CHATMARK_BASE_URL"); value != "" {
		a.config = provider.Config{ID: "environment", Kind: "openai", BaseURL: value}
	}
	if value := os.Getenv("CHATMARK_MODEL"); value != "" {
		a.config.Model = value
	}
	if value := os.Getenv("CHATMARK_API_KEY"); value != "" {
		a.config.APIKey = value
	}
	if failure := errors.Join(configErr, stateErr, err); failure != nil {
		a.reportProblem(failure.Error())
	}
	roots := slices.Clone(a.preferences.WorkspaceRoots)
	for path := range a.state.Workspaces {
		roots = append(roots, path)
	}
	if a.store != nil {
		roots = append(roots, a.store.Root)
	}
	a.workspaceOptions = canonicalRoots(roots)
	return a, nil
}

func canonicalRoots(paths []string) []string {
	var result []string
	for _, path := range paths {
		if path == "" {
			continue
		}
		path = canonicalWorkspacePath(path)
		if !slices.Contains(result, path) {
			result = append(result, path)
		}
	}
	slices.Sort(result)
	return result
}

func canonicalWorkspacePath(path string) string {
	if path == "" {
		return ""
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if canonical, err := filepath.EvalSymlinks(path); err == nil {
		return canonical
	}
	return path
}

func loadWorkspaceLocation(root, name string, navigation map[string]settings.Navigation) (*workspace.Store, []workspace.Entry, *workspace.File, error) {
	if name != "" {
		var err error
		root, err = workspace.CreateRoot(root, name)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	return loadWorkspace(root, navigation)
}

func loadWorkspace(root string, navigation map[string]settings.Navigation) (*workspace.Store, []workspace.Entry, *workspace.File, error) {
	s, err := workspace.Open(root)
	if err != nil {
		return nil, nil, nil, err
	}
	entries, listErr := s.ListAll()
	listErr = errors.Join(listErr, localtools.InstallWorkspaceSkills(s.Root))
	nav := navigation[s.Root]
	for _, entry := range entries {
		if nav.ChatID != "" && entry.ID == nav.ChatID || nav.ChatID == "" && nav.ChatPath != "" && entry.Path == nav.ChatPath {
			file, err := s.Read(entry.Path)
			if err != nil {
				return s, entries, nil, errors.Join(listErr, err)
			}
			return s, entries, &file, listErr
		}
	}
	return s, entries, nil, listErr
}

func connection(p settings.Provider) provider.Config {
	headers := make(map[string]string, len(p.Headers))
	for key, value := range p.Headers {
		headers[key] = value
	}
	return provider.Config{ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: p.APIKey, Model: settings.Value(p.DefaultModel), Headers: headers, TimeoutSeconds: p.TimeoutSeconds, MaxOutputTokens: p.MaxOutputTokens, ThinkingModes: slices.Clone(p.ThinkingModes)}
}

func (a *app) selectProvider(id string) {
	for _, p := range a.preferences.Providers {
		if p.ID == id {
			a.config = connection(p)
			if id == settings.Value(a.preferences.DefaultProvider) && settings.Value(a.preferences.DefaultModel) != "" {
				a.config.Model = settings.Value(a.preferences.DefaultModel)
			}
			return
		}
	}
	if len(a.preferences.Providers) > 0 {
		a.config = connection(a.preferences.Providers[0])
	} else {
		a.config = provider.Config{}
	}
}

func (a *app) restoreSelection() {
	if a.store == nil {
		return
	}
	nav := a.state.Workspaces[a.store.Root]
	if a.file != nil && settings.Value(a.file.Document.Meta.DefaultProvider) != "" {
		id := settings.Value(a.file.Document.Meta.DefaultProvider)
		a.selectProvider(id)
		if a.config.ID == id {
			a.config.Model = settings.Value(a.file.Document.Meta.DefaultModel)
		}
	}
	if nav.Provider == "" {
		return
	}
	a.selectProvider(nav.Provider)
	if a.config.ID == nav.Provider {
		a.config.Model = nav.Model
	}
}

func (a *app) selectChatModel() {
	if a.file == nil {
		return
	}
	id := settings.Value(a.file.Document.Meta.DefaultProvider)
	if id == "" {
		return
	}
	a.selectProvider(id)
	if a.config.ID == id {
		a.config.Model = settings.Value(a.file.Document.Meta.DefaultModel)
	}
}

func (a *app) persistSession() {
	if a.store == nil || a.stateWriter == nil {
		return
	}
	a.state.Workspace = a.store.Root
	a.state.SidebarWidth, a.state.SidebarHidden = a.sidebarWidth, a.sidebarHidden
	if a.state.Workspaces == nil {
		a.state.Workspaces = map[string]settings.Navigation{}
	}
	if a.file == nil || !a.file.IsDraft() {
		nav := settings.Navigation{Provider: a.config.ID, Model: a.config.Model}
		if a.file != nil {
			nav.ChatID, nav.ChatPath = a.file.Document.Meta.ID, a.file.Path
		}
		a.state.Workspaces[a.store.Root] = nav
	}
	a.writeNavigationState()
}

func (a *app) writeNavigationState() {
	if a.stateWriter == nil {
		return
	}
	result := a.stateWriter.Write(a.state)
	go func() {
		if err := <-result; err != nil {
			a.update(func() { a.reportProblem(err.Error()) })
		}
	}()
}

func (a *app) rememberWorkspace() {
	if a.store == nil {
		return
	}
	a.preferences.WorkspaceRoot = a.store.Root
	if !slices.Contains(a.preferences.WorkspaceRoots, a.store.Root) {
		a.preferences.WorkspaceRoots = append(a.preferences.WorkspaceRoots, a.store.Root)
	}
	a.persistSession()
}
