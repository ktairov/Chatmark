package desktop

import (
	"context"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
)

type settingsUI struct {
	settingsBraveInput, settingsOutputTokens string
	settingsBraveRemove                      bool
	settingsNotice, settingsThemePreview     string
	providerEditorOpen, providerAdvanced     bool
	chatGPTAccounts                          map[string]*chatGPTAccountView
	providerQuery, providerManualModel       string
	settingsResources                        *settingsResources
	shortcutEditing, shortcutSearch          string
	settingsSection                          string
	settingsOpen                             bool
	settingsDraft                            *settings.Settings
	settingsBaseline                         []byte
	settingsProvider                         int
	settingsHeaders                          string
	settingsError                            string
	catalogs                                 map[string][]provider.Model
	catalogBusy                              bool
	ollamaDraftCatalogs                      map[string]ollamaCatalog
}

type sidebarUI struct {
	treeMenu                        *treeMenuState
	treeMenuFocus                   string
	sidebarWidth                    float32
	chatsCollapsed, pinnedCollapsed bool
	tagManager                      bool
	sidebarSelectionKey             string
	sidebarSort                     string
	branchExpanded                  map[string]bool
	sidebarHidden                   bool
	sidebarSearchCache              sidebarSearchCache
	query                           string
	focusSearch                     bool
	folders                         []string
	activeFolder                    string
	showArchive                     bool
	tagFilter                       string
	expanded                        map[string]bool
}

type generationState struct {
	generations      map[string]*chatGeneration
	toolActivities   map[string]map[string][]toolActivityRow
	activeGeneration *chatGeneration
	openingChat      *chatOpen
	readingChat      bool
	cancel           context.CancelFunc
	stopResponse     context.CancelFunc
	live             *conversation.Message
	pending          []conversation.Message
}
