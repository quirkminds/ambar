import { AUTH_RETURN_PARAMS, readAuthReturn } from "@ambar/core";
import { AuthFlow } from "@ambar/ui/components/auth-flow";
import { IRIS_ENTRY, withIrisEntry } from "@ambar/ui/components/iris";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";

import { apiUrl } from "../api-url.ts";
import { useAppSession } from "../session.ts";

const SETTINGS = { pathname: "/settings", search: `?${IRIS_ENTRY.param}=${IRIS_ENTRY.value}` };

const INTO_THE_APP = { pathname: "/", search: `?${IRIS_ENTRY.param}=${IRIS_ENTRY.value}` };

// The same flow as the landing (sign in, or sign up with a link under the form), ending the same way:
// the iris closes onto the logo and opens on the moments (AppLayout opens it on the iris entry flag).
export function LoginRoute() {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  // What the browser came back with (email link, Google or GitHub), read once and then removed from the
  // URL so one-time values don't linger in history.
  const [authReturn] = useState(() => readAuthReturn(params) ?? undefined);
  const { refresh, session } = useAppSession();
  const upgrade = params.get("upgrade") === "plus";
  const destination = upgrade ? SETTINGS : INTO_THE_APP;
  const returnTo = `${window.location.origin}/login${upgrade ? "?upgrade=plus" : ""}`;
  // Started when the flow ends, so the read runs while the iris closes, not after.
  const finishing = useRef(false);
  const sessionRead = useRef<Promise<void>>(Promise.resolve());
  // Back from a provider signed in: the iris is still shut (index.html painted it), open it on the moments.
  const signedInByProvider = authReturn?.kind === "provider";

  useEffect(() => {
    if (signedInByProvider) {
      void refresh().then(() => navigate(destination, { replace: true }));

      return;
    }

    if (upgrade && session && !authReturn && !finishing.current) {
      void navigate(SETTINGS, { replace: true });

      return;
    }

    if (AUTH_RETURN_PARAMS.some((param) => params.has(param))) {
      const next = new URLSearchParams(params);

      for (const param of AUTH_RETURN_PARAMS) {
        next.delete(param);
      }

      setParams(next, { replace: true });
    }
  }, [authReturn, destination, navigate, params, refresh, session, setParams, signedInByProvider, upgrade]);

  if (signedInByProvider) {
    return null;
  }

  return (
    <section className="overflow-hidden rounded-3xl border bg-card">
      <AuthFlow
        initialMode="sign-in"
        apiUrl={apiUrl}
        authReturn={authReturn}
        // The email link comes back here, where a moment attached in this flow is saved.
        returnTo={returnTo}
        // Google and GitHub too, with the iris shut (index.html paints it before any JS) until we're in.
        providerReturnTo={() => withIrisEntry(returnTo)}
        onSignedIn={() => {
          finishing.current = true;
          sessionRead.current = refresh();
        }}
        onExit={() => {
          // Fully shut and the header has the new session: open onto the moments.
          void sessionRead.current.then(() => navigate(destination, { replace: true }));
        }}
      />
    </section>
  );
}
