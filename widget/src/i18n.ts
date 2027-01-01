// Built-in translations for the embeddable website widget (matches Greetwell's 5 locales).

export type LocaleCode = 'en' | 'de' | 'fr' | 'pt-BR' | 'he'

export interface WidgetMessages {
  dir: 'ltr' | 'rtl'
  openLabel: string
  closeLabel: string
  defaultTitle: string
  defaultGreeting: string
  languageLabel: string
  chat: string
  back: string
  newMessage: string
  past: string
  more: string
  unread: string
  failed: string
  sending: string
  retry: string
  removed: string
  emailed: string
  closed: string
  ticketSubmitted: string
  ticketInProgress: string
  ticketWaiting: string
  ticketResolved: string
  write: string
  send: string
  attach: string
  remove: string
  limit: string
  long: string
  typing: string
  away: string
  returns: string
  email: string
  also: string
  change: string
  forget: string
  confirm: string
  cancel: string
  localOnly: string
  lost: string
  blocked: string
  program: string
  daily: string
  limited: string
  error: string
  you: string
  other: string
  unknown: string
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
    chat: 'Chat',
    back: 'Back',
    newMessage: 'New message',
    past: 'Past chats',
    more: 'Show more',
    unread: 'Unread answer',
    failed: 'Not sent',
    sending: 'Sending',
    retry: 'Try again',
    removed: 'Message removed',
    emailed: 'Answered by email',
    closed: 'Chat closed',
    ticketSubmitted: 'Submitted',
    ticketInProgress: 'In progress',
    ticketWaiting: 'Waiting on you',
    ticketResolved: 'Resolved',
    write: 'Write a message',
    send: 'Send',
    attach: 'Attach files',
    remove: 'Remove',
    limit: 'Up to 10 files, 10 MB each, 25 MB total.',
    long: 'Use up to 10,000 characters.',
    typing: '{name} is typing…',
    away: 'We’re away. Answers may take longer.',
    returns: 'We’re away. Back {day} at {time}.',
    email: 'Email me the answer (optional)',
    also: 'Answers also go to {email}',
    change: 'Change',
    forget: 'Forget this device',
    confirm: 'Forget this device? The team keeps the chats.',
    cancel: 'Cancel',
    localOnly: 'Forgotten here. We couldn’t reach the server.',
    lost: 'This chat is no longer available on this device. A previous message may have arrived.',
    blocked: 'Chat is unavailable.',
    program: 'Programs can’t be sent. Put it in a ZIP file if the team asked for it.',
    daily: 'You’ve reached today’s limit. Try again tomorrow.',
    limited: 'Try again at {time}.',
    error: 'Something went wrong. Please try again.',
    you: 'You',
    other: 'Visitor',
    unknown: 'We can’t tell who you are. Please try again.',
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
    chat: 'Chat',
    back: 'Zurück',
    newMessage: 'Neue Nachricht',
    past: 'Bisherige Chats',
    more: 'Mehr anzeigen',
    unread: 'Ungelesene Antwort',
    failed: 'Nicht gesendet',
    sending: 'Wird gesendet',
    retry: 'Erneut versuchen',
    removed: 'Nachricht entfernt',
    emailed: 'Per E-Mail beantwortet',
    closed: 'Chat beendet',
    ticketSubmitted: 'Eingereicht',
    ticketInProgress: 'In Bearbeitung',
    ticketWaiting: 'Wir warten auf Ihre Antwort',
    ticketResolved: 'Gelöst',
    write: 'Nachricht schreiben',
    send: 'Senden',
    attach: 'Dateien anhängen',
    remove: 'Entfernen',
    limit: 'Bis zu 10 Dateien, je 10 MB, insgesamt 25 MB.',
    long: 'Höchstens 10.000 Zeichen.',
    typing: '{name} schreibt…',
    away: 'Wir sind abwesend. Antworten können länger dauern.',
    returns: 'Wir sind abwesend. Wieder da am {day} um {time}.',
    email: 'Antwort per E-Mail (optional)',
    also: 'Antworten gehen auch an {email}',
    change: 'Ändern',
    forget: 'Dieses Gerät vergessen',
    confirm: 'Dieses Gerät vergessen? Das Team behält die Chats.',
    cancel: 'Abbrechen',
    localOnly: 'Hier vergessen. Der Server war nicht erreichbar.',
    lost: 'Dieser Chat ist auf diesem Gerät nicht mehr verfügbar. Eine frühere Nachricht könnte angekommen sein.',
    blocked: 'Der Chat ist nicht verfügbar.',
    program: 'Programme können nicht gesendet werden. Wenn das Team darum gebeten hat, verpacken Sie das Programm in eine ZIP-Datei.',
    daily: 'Sie haben das Tageslimit erreicht. Versuchen Sie es morgen erneut.',
    limited: 'Ab {time} erneut versuchen.',
    error: 'Etwas ist schiefgegangen. Bitte erneut versuchen.',
    you: 'Sie',
    other: 'Gast',
    unknown: 'Wir können Sie nicht erkennen. Bitte versuchen Sie es erneut.',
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
    chat: 'Discussion',
    back: 'Retour',
    newMessage: 'Nouveau message',
    past: 'Discussions précédentes',
    more: 'Afficher plus',
    unread: 'Réponse non lue',
    failed: 'Non envoyé',
    sending: 'Envoi en cours',
    retry: 'Réessayer',
    removed: 'Message supprimé',
    emailed: 'Réponse par e-mail',
    closed: 'Discussion terminée',
    ticketSubmitted: 'Envoyé',
    ticketInProgress: 'En cours',
    ticketWaiting: 'En attente de votre réponse',
    ticketResolved: 'Résolu',
    write: 'Écrire un message',
    send: 'Envoyer',
    attach: 'Joindre des fichiers',
    remove: 'Retirer',
    limit: '10 fichiers maximum, 10 Mo chacun, 25 Mo au total.',
    long: '10 000 caractères maximum.',
    typing: '{name} écrit…',
    away: 'Nous sommes absents. La réponse peut prendre plus de temps.',
    returns: 'Nous sommes absents. Retour {day} à {time}.',
    email: 'Réponse par e-mail (facultatif)',
    also: 'Les réponses sont aussi envoyées à {email}',
    change: 'Modifier',
    forget: 'Oublier cet appareil',
    confirm: 'Oublier cet appareil ? L’équipe conserve les discussions.',
    cancel: 'Annuler',
    localOnly: 'Appareil oublié ici. Serveur inaccessible.',
    lost: 'Cette discussion n’est plus disponible sur cet appareil. Un message précédent a pu arriver.',
    blocked: 'La discussion est indisponible.',
    program: 'Impossible d’envoyer des programmes. Si l’équipe vous l’a demandé, placez le programme dans un fichier ZIP.',
    daily: 'Vous avez atteint la limite du jour. Réessayez demain.',
    limited: 'Réessayez à {time}.',
    error: 'Une erreur est survenue. Veuillez réessayer.',
    you: 'Vous',
    other: 'Visiteur',
    unknown: 'Nous ne pouvons pas vous identifier. Veuillez réessayer.',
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
    chat: 'Conversa',
    back: 'Voltar',
    newMessage: 'Nova mensagem',
    past: 'Conversas anteriores',
    more: 'Mostrar mais',
    unread: 'Resposta não lida',
    failed: 'Não enviada',
    sending: 'Enviando',
    retry: 'Tentar novamente',
    removed: 'Mensagem removida',
    emailed: 'Resposta por e-mail',
    closed: 'Conversa encerrada',
    ticketSubmitted: 'Enviado',
    ticketInProgress: 'Em andamento',
    ticketWaiting: 'Aguardando sua resposta',
    ticketResolved: 'Resolvido',
    write: 'Escreva uma mensagem',
    send: 'Enviar',
    attach: 'Anexar arquivos',
    remove: 'Remover',
    limit: 'Até 10 arquivos, 10 MB cada, 25 MB no total.',
    long: 'Até 10.000 caracteres.',
    typing: '{name} está digitando…',
    away: 'Estamos ausentes. A resposta pode demorar.',
    returns: 'Estamos ausentes. Voltamos {day} às {time}.',
    email: 'Receber resposta por e-mail (opcional)',
    also: 'As respostas também vão para {email}',
    change: 'Alterar',
    forget: 'Esquecer este dispositivo',
    confirm: 'Esquecer este dispositivo? A equipe mantém as conversas.',
    cancel: 'Cancelar',
    localOnly: 'Esquecido aqui. Não foi possível acessar o servidor.',
    lost: 'Esta conversa não está mais disponível neste dispositivo. Uma mensagem anterior pode ter chegado.',
    blocked: 'Conversa indisponível.',
    program: 'Não é possível enviar programas. Se a equipe pediu o programa, coloque-o em um arquivo ZIP.',
    daily: 'Você atingiu o limite de hoje. Tente novamente amanhã.',
    limited: 'Tente novamente às {time}.',
    error: 'Algo deu errado. Tente novamente.',
    you: 'Você',
    other: 'Visitante',
    unknown: 'Não conseguimos identificar você. Tente novamente.',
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
    chat: 'שיחה',
    back: 'חזרה',
    newMessage: 'הודעה חדשה',
    past: 'שיחות קודמות',
    more: 'הצגת עוד',
    unread: 'תשובה שלא נקראה',
    failed: 'לא נשלחה',
    sending: 'בשליחה',
    retry: 'ניסיון נוסף',
    removed: 'ההודעה הוסרה',
    emailed: 'נשלחה תשובה בדוא״ל',
    closed: 'השיחה נסגרה',
    ticketSubmitted: 'הוגש',
    ticketInProgress: 'בטיפול',
    ticketWaiting: 'ממתינים לתשובתך',
    ticketResolved: 'נפתר',
    write: 'כתיבת הודעה',
    send: 'שליחה',
    attach: 'צירוף קבצים',
    remove: 'הסרה',
    limit: 'עד 10 קבצים, 10 מ״ב כל אחד, 25 מ״ב בסך הכול.',
    long: 'עד 10,000 תווים.',
    typing: '{name} מקליד/ה…',
    away: 'אנחנו לא זמינים כרגע. התשובה עלולה להתעכב.',
    returns: 'אנחנו לא זמינים. נחזור ב{day} בשעה {time}.',
    email: 'קבלת תשובה בדוא״ל (לא חובה)',
    also: 'התשובות נשלחות גם אל {email}',
    change: 'שינוי',
    forget: 'שכחת המכשיר הזה',
    confirm: 'לשכוח את המכשיר הזה? השיחות יישמרו אצל הצוות.',
    cancel: 'ביטול',
    localOnly: 'המכשיר נשכח כאן. לא ניתן להתחבר לשרת.',
    lost: 'השיחה אינה זמינה עוד במכשיר הזה. ייתכן שהודעה קודמת הגיעה.',
    blocked: 'השיחה אינה זמינה.',
    program: 'אי אפשר לשלוח תוכניות. אם הצוות ביקש את התוכנית, יש להכניס אותה לקובץ ZIP.',
    daily: 'הגעת למגבלה היומית. אפשר לנסות שוב מחר.',
    limited: 'אפשר לנסות שוב בשעה {time}.',
    error: 'משהו השתבש. נא לנסות שוב.',
    you: 'אני',
    other: 'מבקר',
    unknown: 'לא הצלחנו לזהות אותך. נא לנסות שוב.',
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
