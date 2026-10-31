# Response cost

## Implemented: OpenRouter

Chatmark captures OpenRouter's `usage.cost` from raw streaming frames and saves the reported charge in USD in the existing message `cost` metadata. It does not calculate prices from visible text or token-rate estimates. The sum of known saved message charges is shown to the left of the day/night toggle for the current conversation. Compacted and hidden messages still contribute because changing context does not refund their charges. If no message has a known charge, no total is shown; unknown charges are excluded, not treated as free usage. This is a recorded subtotal, not a complete expense ledger. Saved scheduled-task results also show their individual charge. Prices are displayed in USD rounded to $0.001 (one tenth of a cent); the original values are kept unrounded in Markdown. Costs remain available when reopening the conversation, including encrypted conversations after unlocking.

A response can involve multiple model requests. Their charges are summed, including native tool rounds, formatting corrections and stream recovery. Repeated usage frames update one request's charge rather than adding it twice. A reported zero is preserved for free requests. Missing or invalid cost data, including a request interrupted before usage arrives, makes the total unknown; no price is shown instead of inventing zero or presenting a known subtotal as the complete charge. HTTP failures without cost metadata are treated conservatively as unknown too.

Continue adds the new cost to the original message only when both are known. Compaction stores the cost on its summary, including a rejected first draft followed by a successful quality retry. Failed generation without a saved completion has no complete price. Model calls made by scheduled tasks use the same accounting. The price excludes separately billed external tools such as Brave Search and is not an account balance, invoice, tax calculation, or credit-purchase fee.

Source: [OpenRouter usage accounting](https://openrouter.ai/docs/cookbook/administration/usage-accounting). The library's normalized usage currently omits cost, so a lightweight raw-frame hook extracts only the charge; raw response text is not retained for billing. No extra provider request is made to obtain pricing. Historical messages are not retroactively priced.

## Future work

- OpenRouter: optional `/generation` lookup by generation ID when streaming usage is missing. Model catalog `pricing` can support an estimate before sending; a catalog estimate must remain distinct from the reported charge.
- OpenAI API: calculate an estimate using actual input/output, cache reads/writes and the applicable model/service-tier/context rates. Preserve the tariff used at generation time.
- Anthropic: account for ordinary input/output, cache reads and cache writes by TTL.
- Gemini: account for the paid/free tier, prompt/cache/output/thinking tokens and applicable pricing thresholds.
- Ollama Cloud: estimate for per-token plans using published rates, including off-peak pricing. Local inference has no model-provider charge.
- ChatGPT OAuth: keep subscription usage separate from API prices; do not label it as a zero-dollar API request or assume an API tariff is the user's charge.
- OpenAI-compatible services: use their reported price when supported or explicit user-supplied rates; never infer pricing from the model name alone.
- A separate expense journal and Usage screen grouped by date, provider and model. Message costs alone are not a complete spending ledger: deleted/regenerated messages, rejected compactions, unchanged monitoring runs without a saved message and failed requests can disappear from message-based totals. Do not present those totals as complete account spending.

Per-request accounting, decimal-safe totals, request-ID deduplication and the accuracy/source of each price should precede aggregate spending reports. No administrative API key is required for this first stage.
