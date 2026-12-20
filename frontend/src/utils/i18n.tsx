import { createContext, useContext, useMemo, type ReactNode } from 'react';

export type AppLang = 'vi' | 'en' | 'zh';

export function normalizeLang(raw?: string): AppLang {
  const v = (raw || '').trim().toLowerCase();
  if (v === 'en' || v.startsWith('en-')) return 'en';
  if (v === 'zh' || v.startsWith('zh-')) return 'zh';
  return 'vi';
}

export function trLang(lang: AppLang, vi: string, en: string, zh: string): string {
  if (lang === 'en') return en;
  if (lang === 'zh') return zh;
  return vi;
}

interface I18nContextValue {
  lang: AppLang;
  tr: (vi: string, en: string, zh: string) => string;
}

const I18nContext = createContext<I18nContextValue>({
  lang: 'vi',
  tr: (vi) => vi,
});

export function I18nProvider({
  language,
  children,
}: {
  language?: string;
  children: ReactNode;
}) {
  const lang = normalizeLang(language);
  const value = useMemo<I18nContextValue>(
    () => ({
      lang,
      tr: (vi: string, en: string, zh: string) => trLang(lang, vi, en, zh),
    }),
    [lang],
  );
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  return useContext(I18nContext);
}
