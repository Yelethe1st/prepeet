/**
 * The destinations the application names in more than one place.
 *
 * Deliberately short. A route constant for every path would be a second, worse
 * router; these are the ones where two files have to agree about a destination
 * and where disagreeing is silent.
 */

/**
 * Where somebody lands once they are signed in and nothing more specific was
 * asked for.
 *
 * Eight places decided this independently and all of them said `/practice`,
 * which was the session history: a person signing in arrived at a list of what
 * they had already done. The information architecture has always called
 * `/candidate/dashboard` the home, and the dashboard did not exist, so the list
 * stood in for it.
 *
 * One constant rather than eight literals, because the failure is silent. A
 * ninth screen added tomorrow picks whichever destination its author last saw,
 * and the product ends up with two homes and no way to tell which is current.
 */
export const HOME = "/dashboard";
