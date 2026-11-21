package conversation

type ArticleSource struct {
	ConversationID string `yaml:"conversation_id"`
	MessageID      string `yaml:"message_id"`
}

func NewArticle(id, title, content, folder, provider, model string, source ArticleSource) (Document, error) {
	d, err := New(title)
	if err != nil {
		return d, err
	}
	m := NewMessage("assistant", content)
	m.Provider, m.Model = provider, model
	d, err = d.Append(m)
	if err != nil {
		return d, err
	}
	d, err = d.WithModel(provider, model)
	if err != nil {
		return d, err
	}
	return d.withHeader(map[string]any{"id": id, "folder": folder, "article_source": source})
}
