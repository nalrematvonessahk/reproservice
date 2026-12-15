import { LANGS, setLang, t, useLang } from "../i18n";
import type { Lang } from "../i18n";

export default function LangSelect() {
  const lang = useLang();
  return (
    <select className="lang-select" aria-label={t("Interface language")} value={lang} onChange={(e) => setLang(e.target.value as Lang)}>
      {LANGS.map((l) => (
        <option key={l.code} value={l.code} lang={l.code}>
          {l.name}
        </option>
      ))}
    </select>
  );
}
