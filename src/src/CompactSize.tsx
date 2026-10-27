import { useI18n } from "./i18n";
import type { Message } from "./model";

export function compactSourceCharacters(messages: Message[], summary: Message): number | undefined {
  const ids = new Set(summary.source_message_ids);
  if (!ids.size) return undefined;
  const sources = messages.filter(message => ids.has(message.id));
  if (sources.length !== ids.size) return undefined;
  return sources.reduce((count, message) => count + [...message.content].length, 0);
}

export function CompactSize({ input, content }: { input: number; content: string }) {
  const {t,locale}=useI18n();
  const output = [...content].length;
  const retained = input ? Math.round(output / input * 100) : 0;
  return <span className="chip" title={t("{value0}% of source text length retained; length does not guarantee fidelity",{value0:retained})}>
    {input.toLocaleString(locale)} → {output.toLocaleString(locale)}{" "}{t("chars")}</span>;
}
