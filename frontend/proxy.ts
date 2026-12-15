import { NextResponse, type NextRequest } from "next/server";

/** Sends visitors without a session cookie to the login page. The API still verifies every token. */
export function proxy(req: NextRequest) {
  if (!req.cookies.has("kdm_session")) {
    const url = req.nextUrl.clone();
    url.pathname = "/login";
    url.search = req.nextUrl.pathname === "/" ? "" : `?next=${encodeURIComponent(req.nextUrl.pathname)}`;
    return NextResponse.redirect(url);
  }
  return NextResponse.next();
}

export const config = {
  matcher: ["/((?!api|login|_next/static|_next/image|favicon.ico|icon.svg).*)"],
};
