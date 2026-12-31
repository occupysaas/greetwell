// Built-in translations for the embeddable website widget (matches Greetwell's 5 locales).

export type LocaleCode = 'en' | 'de' | 'fr' | 'pt-BR' | 'he'

export interface WidgetMessages {
  dir: 'ltr' | 'rtl'
  openLabel: string
  closeLabel: string
  defaultTitle: string
  defaultGreeting: string
  languageLabel: string
  noticeHeading: string
  unknown: string
  noticeBody: string
  keyboardHint: string
  openedStatus: string
  closedStatus: string
}

export const SUPPORTED_LOCALES: readonly LocaleCode[] = ['en', 'de', 'fr', 'pt-BR', 'he']

export const MESSAGES: Record<LocaleCode, WidgetMessages> = {
  en: {
    dir: 'ltr',
    openLabel: 'Open support widget',
    closeLabel: 'Close support widget',
    defaultTitle: 'Support',
    defaultGreeting: 'Hi! How can we help?',
    languageLabel: 'Language',
    noticeHeading: 'Support shell ready',
    unknown: 'We can’t tell who you are. Please try again.',
    noticeBody: 'Live visitor messaging will appear here once enabled.',
    keyboardHint: 'Press Escape to close.',
    openedStatus: 'Support dialog opened.',
    closedStatus: 'Support dialog closed.',
  },
  de: {
    dir: 'ltr',
    openLabel: 'Support-Widget öffnen',
    closeLabel: 'Support-Widget schließen',
    defaultTitle: 'Support',
    defaultGreeting: 'Hallo! Wie können wir helfen?',
    languageLabel: 'Sprache',
    noticeHeading: 'Support-Widget bereit',
    unknown: 'Wir können Sie nicht erkennen. Bitte versuchen Sie es erneut.',
    noticeBody: 'Live-Nachrichten für Besucher erscheinen hier, sobald sie aktiviert sind.',
    keyboardHint: 'Zum Schließen Escape drücken.',
    openedStatus: 'Support-Dialog geöffnet.',
    closedStatus: 'Support-Dialog geschlossen.',
  },
  fr: {
    dir: 'ltr',
    openLabel: 'Ouvrir le widget d’assistance',
    closeLabel: 'Fermer le widget d’assistance',
    defaultTitle: 'Assistance',
    defaultGreeting: 'Bonjour ! Comment pouvons-nous vous aider ?',
    languageLabel: 'Langue',
    noticeHeading: 'Widget d’assistance prêt',
    unknown: 'Nous ne pouvons pas vous identifier. Veuillez réessayer.',
    noticeBody: 'La messagerie en direct pour les visiteurs apparaîtra ici dès son activation.',
    keyboardHint: 'Appuyez sur Échap pour fermer.',
    openedStatus: 'Fenêtre d’assistance ouverte.',
    closedStatus: 'Fenêtre d’assistance fermée.',
  },
  'pt-BR': {
    dir: 'ltr',
    openLabel: 'Abrir widget de suporte',
    closeLabel: 'Fechar widget de suporte',
    defaultTitle: 'Suporte',
    defaultGreeting: 'Olá! Como podemos ajudar?',
    languageLabel: 'Idioma',
    noticeHeading: 'Widget de suporte pronto',
    unknown: 'Não conseguimos identificar você. Tente novamente.',
    noticeBody: 'As mensagens ao vivo para visitantes aparecerão aqui quando estiverem ativas.',
    keyboardHint: 'Pressione Escape para fechar.',
    openedStatus: 'Janela de suporte aberta.',
    closedStatus: 'Janela de suporte fechada.',
  },
  he: {
    dir: 'rtl',
    openLabel: 'פתח את חלונית התמיכה',
    closeLabel: 'סגור את חלונית התמיכה',
    defaultTitle: 'תמיכה',
    defaultGreeting: 'שלום! איך אפשר לעזור?',
    languageLabel: 'שפה',
    noticeHeading: 'חלונית התמיכה מוכנה',
    unknown: 'לא הצלחנו לזהות אותך. נא לנסות שוב.',
    noticeBody: 'הודעות חיות למבקרים יופיעו כאן לאחר הפעלתן.',
    keyboardHint: 'לחצו על Escape כדי לסגור.',
    openedStatus: 'חלונית התמיכה נפתחה.',
    closedStatus: 'חלונית התמיכה נסגרה.',
  },
}

export const LOCALE_NAMES: Record<LocaleCode, string> = {
  en: 'English',
  de: 'Deutsch',
  fr: 'Français',
  'pt-BR': 'Português (Brasil)',
  he: 'עברית',
}

export function normalizeLocale(raw: unknown, allowed: readonly LocaleCode[]): LocaleCode | null {
  if (typeof raw !== 'string') return null
  const clean = raw.trim()
  if (!clean || clean.length > 16) return null
  const lower = clean.toLowerCase()
  for (const code of allowed) {
    if (code.toLowerCase() === lower) return code
  }
  const base = lower.split('-')[0]
  if (base === 'iw' && allowed.includes('he')) return 'he'
  for (const code of allowed) {
    if (code.toLowerCase().split('-')[0] === base) return code
  }
  return null
}

export function resolveLocale(
  requested: unknown,
  navigatorLanguages: readonly string[] | undefined,
  defaultLanguage: LocaleCode,
  enabled: readonly LocaleCode[],
): LocaleCode {
  const allowed = enabled.length > 0 ? enabled : SUPPORTED_LOCALES
  const forced = normalizeLocale(requested, allowed)
  if (forced) return forced
  if (navigatorLanguages) {
    for (const lang of navigatorLanguages) {
      const hit = normalizeLocale(lang, allowed)
      if (hit) return hit
    }
  }
  return allowed.includes(defaultLanguage) ? defaultLanguage : allowed[0]!
}
