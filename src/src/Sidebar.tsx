import { useI18n } from "./i18n";
import { useEffect, useState, type MouseEvent, type RefObject, type ReactNode } from "react";
import { DndContext, DragOverlay, PointerSensor, pointerWithin, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { Download, Folder, FolderPlus, MessageSquarePlus, Search, Settings, Square, Tag, X } from "lucide-react";
import { tagKey } from "./TagEditor";
import { displayBinding, effectiveBinding } from "./keybindings";
import { ChatsRoot, FolderTreeItem, PinnedSection, TreeItem, type FolderNode, type SidebarDrag } from "./SidebarTree";
import type { AppSettings, ConversationMeta, ConversationNode } from "./model";
import "./sidebar-search.css";

type SortMode = "updated" | "created" | "title";
type SidebarProps = {
  settings: AppSettings | null;
  selectedFolder: string;
  search: string;
  searchRef: RefObject<HTMLInputElement | null>;
  selectedTags: string[];
  archiveView: boolean;
  tasksView?: boolean;
  onTasksChange?: (value:boolean)=>void;
  taskList?: ReactNode;
  sortMode: SortMode;
  pinnedItems: ConversationMeta[];
  regularItems: ConversationMeta[];
  tree: ConversationNode[];
  folderTree: FolderNode[];
  activeId: string;
  runningIds: Set<string>;
  unlockedId: string | null;
  parents: Map<string, ConversationMeta>;
  allTags: { name: string; count: number }[];
  onSettings: () => void;
  onNewFolder: () => void;
  onNewConversation: () => void;
  onSearchChange: (value: string) => void;
  onArchiveChange: (value: boolean) => void;
  onSortChange: (value: SortMode) => void;
  onSelectFolder: (path: string) => void;
  onSelect: (id: string) => void;
  onConversationMenu: (event: MouseEvent, id: string) => void;
  onFolderMenu: (event: MouseEvent, path: string) => void;
  onRootMenu: (event: MouseEvent) => void;
  onOpenParent: (parent: ConversationMeta, messageId: string | null) => void;
  onDropConversation: (id: string, folder: string) => void;
  onDropFolder: (path: string, parent: string) => void;
  onManageTags: () => void;
  onTagSelect: (tag: string) => void;
  onSwitchWorkspace: (path: string) => void;
  onManageWorkspaces: () => void;
  onImportConversation: () => void;
};

export function Sidebar({
  settings, selectedFolder, search, searchRef, selectedTags, archiveView, tasksView=false, onTasksChange, taskList, sortMode, pinnedItems,
  regularItems, tree, folderTree, activeId, runningIds, unlockedId, parents, allTags, onSettings, onNewFolder,
  onNewConversation, onSearchChange, onArchiveChange, onSortChange, onSelectFolder, onSelect,
  onConversationMenu, onFolderMenu, onRootMenu, onOpenParent, onDropConversation, onDropFolder,
  onManageTags, onTagSelect, onSwitchWorkspace, onManageWorkspaces, onImportConversation,
}: SidebarProps) {
  const {t}=useI18n();
  const [activeDrag, setActiveDrag] = useState<SidebarDrag | null>(null);
  const [chatsOpen, setChatsOpen] = useState(true);
  useEffect(() => {
    if (search.trim()) setChatsOpen(true);
  }, [search]);
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const endDrag = (event: DragEndEvent) => {
    const dragged = event.active.data.current as SidebarDrag | undefined;
    const folder = event.over?.data.current?.path;
    setActiveDrag(null);
    if (!dragged || typeof folder !== "string") return;
    if (dragged.kind === "folder") onDropFolder(dragged.path, folder);
    else onDropConversation(dragged.id, folder);
  };

  return <aside className="sidebar">
    <header className="brand">
      <button className="sidebar-icon-button" title={t("Settings")} aria-label={t("Settings")} onClick={onSettings}><Settings/></button>
      <div><strong>{t("Chatmark")}</strong><span>{t("Local conversations")}</span></div>
      <nav className="brand-actions" aria-label={t("Create")}>
        <button className="sidebar-icon-button" title={selectedFolder ? t("New folder inside {value0}",{value0:selectedFolder}) : t("New folder")} aria-label={t("New folder")} onClick={onNewFolder}><FolderPlus/></button>
        <button className="sidebar-icon-button" title={t("New conversation")} aria-label={t("New conversation")} onClick={onNewConversation}><MessageSquarePlus/></button>
      </nav>
    </header>
    <div className="search"><Search aria-hidden="true"/><input ref={searchRef} aria-label={t("Search conversations or tags")} value={search} onChange={event => onSearchChange(event.target.value)} placeholder={t("Search or tag:name, name")}/>{search ? <button type="button" className="search-clear" aria-label={t("Clear search")} title={t("Clear search")} onClick={() => { onSearchChange(""); searchRef.current?.focus(); }}><X/></button> : effectiveBinding("chatmark.search",settings?.keybindings) && <kbd>{displayBinding(effectiveBinding("chatmark.search",settings?.keybindings))}</kbd>}</div>
    <nav className="sidebar-tabs">
      <button className={!archiveView&&!tasksView ? "active" : ""} onClick={() => {onTasksChange?.(false);onArchiveChange(false)}}>{t("Conversations")}</button>
      <button className={archiveView&&!tasksView ? "active" : ""} onClick={() => {onTasksChange?.(false);onArchiveChange(true)}}>{t("Archive")}</button>
      {onTasksChange && <button className={tasksView?"active":""} onClick={()=>onTasksChange(true)}>{t("Tasks")}</button>}
      {!tasksView && <select title={t("Sort conversations")} value={sortMode} onChange={event => onSortChange(event.target.value as SortMode)}><option value="updated">{t("Updated")}</option><option value="created">{t("Created")}</option><option value="title">{t("Title")}</option></select>}
    </nav>
    {tasksView ? taskList : <DndContext sensors={sensors} collisionDetection={pointerWithin} onDragStart={event => setActiveDrag(event.active.data.current as SidebarDrag)} onDragCancel={() => setActiveDrag(null)} onDragEnd={endDrag}>
      <div className="conversation-tree">
        {!!pinnedItems.length && <PinnedSection items={pinnedItems} active={activeId} unlockedId={unlockedId} runningIds={runningIds} select={onSelect} menu={onConversationMenu} parents={parents} openParent={onOpenParent}/>}
        {!archiveView && (!search.trim() || regularItems.length>0) && <ChatsRoot open={chatsOpen} selected={selectedFolder === ""} select={() => { onSelectFolder(""); setChatsOpen(value => !value); }} menu={onRootMenu}/>}
        {!archiveView && chatsOpen && folderTree.map(folder => <FolderTreeItem key={folder.path} node={folder} items={regularItems} sortMode={sortMode} active={activeId} unlockedId={unlockedId} runningIds={runningIds} activeDrag={activeDrag} selected={selectedFolder} select={onSelect} selectFolder={onSelectFolder} menuConversation={onConversationMenu} menuFolder={onFolderMenu} parents={parents} openParent={onOpenParent}/>)}
        {(archiveView || chatsOpen) && tree.map(node => <TreeItem key={node.id} node={node} active={activeId} unlockedId={unlockedId} runningIds={runningIds} select={onSelect} menu={onConversationMenu} parents={parents} openParent={onOpenParent} draggable={!archiveView}/>)}
        {!tree.length && !pinnedItems.length && (archiveView || !folderTree.length) && <p className="empty-list">{search || selectedTags.length ? t("Nothing found") : archiveView ? t("Archive is empty") : t("Create your first conversation")}</p>}
      </div>
      <DragOverlay dropAnimation={null}>{activeDrag && <div className="conversation-drag-overlay">{activeDrag.kind === "folder" ? <Folder/> : <MessageSquarePlus/>}<span>{activeDrag.title}</span></div>}</DragOverlay>
    </DndContext>}
    {!tasksView && <div className="tag-section"><div className="tag-section-header"><Tag/><span>{t("Tags")}</span><button onClick={onManageTags}>{t("Manage")}</button></div><div className="tag-section-list">
      {allTags.map(item => <button className={`tag-filter ${selectedTags.some(tag=>tagKey(tag)===tagKey(item.name)) ? "active" : ""}`} key={tagKey(item.name)} aria-pressed={selectedTags.some(tag=>tagKey(tag)===tagKey(item.name))} onClick={() => onTagSelect(item.name)} title={t("Filter by {value0}",{value0:item.name})}><span>{item.name}</span><small>{item.count}</small></button>)}
      {!allTags.length && <p className="tag-section-empty">{t("No tags yet")}</p>}
    </div></div>}
    <footer className="workspace"><Square/><select aria-label={t("Workspace")} title={settings?.workspace_root} value={settings?.workspace_root || ""} onChange={event => onSwitchWorkspace(event.target.value)}>
      {settings?.workspace_roots.map(path => <option key={path} value={path}>{path.split("/").pop() || path}{settings.workspace_roots.filter(other => other.split("/").pop() === path.split("/").pop()).length > 1 ? ` — ${path}` : ""}</option>)}
    </select><button className="icon" title={t("Manage workspaces")} onClick={onManageWorkspaces}><FolderPlus/></button><button className="icon" title={t("Import conversation")} onClick={onImportConversation}><Download/></button></footer>
  </aside>;
}
