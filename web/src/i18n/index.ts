import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import de from './de.json'
import en from './en.json'

const lng = navigator.language.startsWith('de') ? 'de' : 'en'
document.documentElement.lang = lng
void i18n.use(initReactI18next).init({
  resources: { de: { translation: de }, en: { translation: en } },
  lng,
  fallbackLng: 'en',
  interpolation: { escapeValue: false, defaultVariables: { dog: (lng === 'de' ? de : en).app.yourDog } },
})

/** The dog's name from the server; it stands for {{dog}} in every text. */
export function setDog(dog: string) {
  const v = i18n.options.interpolation!
  if (v.defaultVariables!.dog === dog) return
  v.defaultVariables = { dog }
  void i18n.changeLanguage(i18n.language)
}

export default i18n
