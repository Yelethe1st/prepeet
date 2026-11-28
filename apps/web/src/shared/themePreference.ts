/**
 * Which theme the product renders in.
 *
 * Ported from screens/assets/js/theme.js, with one deliberate difference: the
 * prototype declares a per-page default and uses light on almost every screen,
 * and the product is dark. That is a product decision rather than a port, so it
 * is stated here rather than left as a value somebody finds in a layout.
 */

/** The themes the stylesheets define. Both are complete; neither is a variant. */
export type Theme = "light" | "dark";

/**
 * The theme when nobody has chosen one.
 *
 * Dark. An interview is a long, concentrated session that many people take in
 * the evening, and a bright page for forty minutes is a real cost rather than a
 * matter of taste.
 */
export const DEFAULT_THEME: Theme = "dark";

/** Where an explicit choice is kept. The prototype's key, so a browser that has
 * used the prototype keeps its preference. */
export const STORAGE_KEY = "prepeet.theme";

/**
 * The server-readable copy of the preference.
 *
 * Keeping the same name as localStorage makes it clear that these are two
 * representations of one choice, not two settings with different meanings.
 */
export const COOKIE_NAME = STORAGE_KEY;

/** One year; choosing a theme is a durable preference. */
const COOKIE_MAX_AGE_SECONDS = 60 * 60 * 24 * 365;

/** The attribute the stylesheets key off. */
const ATTRIBUTE = "data-theme";

function isTheme(value: unknown): value is Theme {
  return value === "light" || value === "dark";
}

/** Resolve the untrusted value sent in the request cookie. */
export function themeFromCookie(value: string | undefined): Theme {
  return isTheme(value) ? value : DEFAULT_THEME;
}

/**
 * stored returns an explicit choice, or null.
 *
 * localStorage throws rather than returning null in a private window in some
 * browsers, and wherever a person has blocked site data. A theme module that
 * threw would take the whole page down before anything had rendered, over a
 * preference.
 */
function stored(): Theme | null {
  try {
    const value = window.localStorage.getItem(STORAGE_KEY);
    return isTheme(value) ? value : null;
  } catch {
    return null;
  }
}

/** The cookie is the server's source of truth for the next page request. */
function storedCookie(): Theme | null {
  try {
    const prefix = `${COOKIE_NAME}=`;
    const value = document.cookie
      .split(";")
      .map((part) => part.trim())
      .find((part) => part.startsWith(prefix))
      ?.slice(prefix.length);
    return isTheme(value) ? value : null;
  } catch {
    return null;
  }
}

function persistCookie(theme: Theme): void {
  try {
    document.cookie = `${COOKIE_NAME}=${theme}; Path=/; Max-Age=${COOKIE_MAX_AGE_SECONDS}; SameSite=Lax`;
  } catch {
    // The theme still applies for this page when cookies are unavailable.
  }
}

/**
 * resolveTheme decides which theme to render.
 *
 * An explicit choice wins; otherwise the default. The operating system's
 * preference is deliberately not consulted: most systems report light, so
 * following it would mean the product's default was effectively light while
 * claiming otherwise. Somebody who wants light chooses it, and the choice
 * sticks.
 */
export function resolveTheme(): Theme {
  return storedCookie() ?? stored() ?? DEFAULT_THEME;
}

/** applyTheme puts the theme on the document. */
export function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute(ATTRIBUTE, theme);
}

/** Everything currently rendering the theme, so a change reaches all of it. */
const listeners = new Set<() => void>();

/**
 * subscribeToTheme reports a change to whoever is displaying it.
 *
 * The theme lives on the document and in storage, neither of which React can
 * see, so a component that shows it has to be told. Two things can change it:
 * this tab, through setTheme, and another tab, which the browser reports as a
 * storage event.
 *
 * It exists because the alternative is reading the stored value into state in
 * an effect, which is a render, then a second render, on every mount. The React
 * compiler rejects that pattern outright, and it is also how two toggles on the
 * same page end up disagreeing: the footer's copy would never hear about the
 * header's click.
 */
export function subscribeToTheme(listener: () => void): () => void {
  // Migrate preferences saved before the server-readable cookie existed. This
  // can happen after hydration: the server already rendered a safe default,
  // and every subsequent request will render the migrated choice directly.
  const theme = resolveTheme();
  applyTheme(theme);
  persistCookie(theme);

  const onStorage = () => {
    applyTheme(resolveTheme());
    listener();
  };

  listeners.add(listener);
  window.addEventListener("storage", onStorage);

  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", onStorage);
  };
}

/**
 * setTheme records a choice and applies it.
 *
 * Applied even when it cannot be stored. Storage refuses in a private window
 * and when a quota is exhausted, and a toggle that appears to do nothing is a
 * worse failure than a preference that does not survive a reload.
 */
export function setTheme(theme: Theme): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, theme);
  } catch {
    // Deliberately ignored. See above.
  }
  persistCookie(theme);
  applyTheme(theme);

  for (const listener of listeners) listener();
}
