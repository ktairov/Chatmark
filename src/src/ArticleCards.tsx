import { useI18n } from "./i18n";
import { createContext, useContext, useMemo, useState, type ReactNode } from "react";
import { Download, FileText, ArrowUpRight } from "lucide-react";
import { api } from "./api";
import type { ConversationMeta } from "./model";
import { useMarkdownNavigation } from "./MarkdownNavigation";
import "./article-cards.css";

const Articles = createContext<{bySource:Map<string,ConversationMeta[]>;workspaceRoot:string}>({bySource:new Map(),workspaceRoot:""});
const sourceKey=(conversationId:string,messageId:string)=>JSON.stringify([conversationId,messageId]);

export function ArticleResultsProvider({items,workspaceRoot,children}:{items:ConversationMeta[];workspaceRoot:string;children:ReactNode}) {
  const value=useMemo(()=>{
    const bySource=new Map<string,ConversationMeta[]>();
    for(const item of items){
      if(item.archived||!item.article_source)continue;
      const key=sourceKey(item.article_source.conversation_id,item.article_source.message_id);
      const group=bySource.get(key)||[];group.push(item);bySource.set(key,group);
    }
    return {bySource,workspaceRoot};
  },[items,workspaceRoot]);
  return <Articles.Provider value={value}>{children}</Articles.Provider>;
}

function ArticleCard({article,workspaceRoot}:{article:ConversationMeta;workspaceRoot:string}) {
  const {t}=useI18n();
  const navigation=useMarkdownNavigation();
  const [exporting,setExporting]=useState(false);
  const [notice,setNotice]=useState("");
  const [error,setError]=useState("");
  const exportMarkdown=async()=>{
    setExporting(true);setError("");setNotice("");
    try {
      const directory=await api.chooseExportFolder("Export Markdown article");
      if(!directory)return;
      const destination=await api.exportArticle(article.id,workspaceRoot,directory);
      setNotice(t("Exported to {value0}",{value0:destination}));
    } catch(error) {setError(String(error));}
    finally {setExporting(false);}
  };
  return <section className="article-card" aria-label={t("Article: {value0}",{value0:article.title})}>
    <FileText/>
    <div className="article-card-content"><div className="article-card-heading"><strong>{article.title}</strong>
      <div className="article-card-actions">
        <button type="button" disabled={!navigation} onClick={()=>void navigation?.open({id:article.id,messageId:null}).catch(navigation.error)}><ArrowUpRight/>{t("Open")}</button>
        <button type="button" disabled={exporting} onClick={()=>void exportMarkdown()}><Download/>{exporting ? t("Exporting…") : t("Export")}</button>
      </div></div>
      <small>{article.folder || t("Workspace root")}</small>
      {notice && <small role="status">{notice}</small>}
      {error && <small className="article-card-error" role="alert">{error}</small>}
    </div>
  </section>;
}

export function ArticleCards({conversationId,messageId}:{conversationId?:string;messageId:string}) {
  const {bySource,workspaceRoot}=useContext(Articles);
  const articles=conversationId?bySource.get(sourceKey(conversationId,messageId))||[]:[];
  return <>{articles.map(article=><ArticleCard key={`${workspaceRoot}/${article.id}`} article={article} workspaceRoot={workspaceRoot}/>)}</>;
}
