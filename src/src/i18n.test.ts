import { describe, expect, it } from "vitest";
import { resolveLanguage, translate } from "./i18n";
import russian from "./locales/ru.json";

describe("interface translation",()=>{
  it("resolves supported system languages and keeps an explicit choice",()=>{
    expect(resolveLanguage("system","ru-RU")).toBe("ru");
    expect(resolveLanguage("system","fr-FR")).toBe("en");
    expect(resolveLanguage("en","ru-RU")).toBe("en");
    expect(resolveLanguage("ru","en-US")).toBe("ru");
    expect(resolveLanguage("unsupported","ru-RU")).toBe("en");
  });
  it("uses English fallback and interpolates parameters once without treating data as markup",()=>{
    expect(translate("Settings","ru")).toBe(russian.Settings);
    expect(translate("Settings","en")).toBe("Settings");
    expect(translate("Untranslated provider diagnostic","ru")).toBe("Untranslated provider diagnostic");
    expect(translate("constructor","ru")).toBe("constructor");
    expect(translate("Remove {value0}","ru",{value0:"<b>{value0}</b>"})).toBe(russian["Remove {value0}"].replace("{value0}","<b>{value0}</b>"));
  });
  it("translates streamed progress while preserving counters and diagnostic data",()=>{
    expect(translate("Preparing article… · 1234 characters","ru")).toBe(russian["Preparing article… · {count} characters"].replace("{count}","1234"));
    expect(translate("Restoring connection · 1/2 · retrying in 3s","ru")).toBe(russian["Restoring connection · {attempt}/{total} · retrying in {seconds}s"].replace("{attempt}","1").replace("{total}","2").replace("{seconds}","3"));
    for(const [source,translation] of Object.entries(russian)){
      expect(translation.trim().length,source).toBeGreaterThan(0);
      const placeholders=new Set(source.match(/\{\w+\}/g)||[]);
      for(const placeholder of translation.match(/\{\w+\}/g)||[])expect(placeholders.has(placeholder),source).toBe(true);
    }
  });
});
