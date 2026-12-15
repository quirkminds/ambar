import { useEffect, useRef, useSyncExternalStore } from "react";

import frame01 from "../assets/sign-in-sequence/frame-01.webp?url";
import frame02 from "../assets/sign-in-sequence/frame-02.webp?url";
import frame03 from "../assets/sign-in-sequence/frame-03.webp?url";
import frame04 from "../assets/sign-in-sequence/frame-04.webp?url";
import frame05 from "../assets/sign-in-sequence/frame-05.webp?url";
import frame06 from "../assets/sign-in-sequence/frame-06.webp?url";
import frame07 from "../assets/sign-in-sequence/frame-07.webp?url";
import frame08 from "../assets/sign-in-sequence/frame-08.webp?url";
import frame09 from "../assets/sign-in-sequence/frame-09.webp?url";
import frame10 from "../assets/sign-in-sequence/frame-10.webp?url";
import frame11 from "../assets/sign-in-sequence/frame-11.webp?url";
import frame12 from "../assets/sign-in-sequence/frame-12.webp?url";
import { SIGN_IN_DITHER } from "../lib/sign-in-dither.ts";

const FRAMES = [frame01, frame02, frame03, frame04, frame05, frame06, frame07, frame08, frame09, frame10, frame11, frame12];

const FRAME_MS = 1000 / SIGN_IN_DITHER.fps;

const PLAY_QUERY = "(min-width: 768px) and (prefers-reduced-motion: no-preference)";

const EMPTY_IMAGE = "data:image/gif;base64,R0lGODlhAQABAAD/ACwAAAAAAQABAAACADs=";

let decodedFrames: Promise<HTMLImageElement[] | null> | null = null;

function loadFrame(src: string): Promise<HTMLImageElement> {
  const image = new Image();

  image.decoding = "async";
  image.src = src;

  return image.decode().then(() => image);
}

/** Decode all 12 frames once and retain references so swapping src never flickers or re-decodes. */
function loadSequence(): Promise<HTMLImageElement[] | null> {
  if (decodedFrames !== null) {
    return decodedFrames;
  }

  decodedFrames = Promise.all(FRAMES.map(loadFrame)).catch(() => {
    // Allow a future mount to retry if the network was offline.
    decodedFrames = null;

    return null;
  });

  return decodedFrames;
}

function canAnimate() {
  try {
    return typeof window !== "undefined" && window.matchMedia(PLAY_QUERY).matches;
  } catch {
    return false;
  }
}

function subscribePlayback(callback: () => void) {
  let query: MediaQueryList;

  try {
    query = window.matchMedia(PLAY_QUERY);
  } catch {
    return () => {};
  }

  if (!("addEventListener" in query)) {
    return () => {};
  }

  query.addEventListener("change", callback);

  return () => query.removeEventListener("change", callback);
}

/**
 * Prepared images only: the sign-in surfaces never load Paper's shader or require a GPU context.
 * All 12 frames decode once and stay warm in memory; a single 4 fps timer swaps one <img>'s src,
 * avoiding multi-layer CSS animation drift, WebKit <canvas> object-fit bugs, and excess VRAM.
 * Hidden tabs, app switches and offscreen panes pause and resync cleanly; phones and reduced motion keep frame 0.
 */
export function SignInShowcase() {
  const container = useRef<HTMLDivElement>(null);
  const frameRef = useRef<HTMLImageElement>(null);
  const allowed = useSyncExternalStore(subscribePlayback, canAnimate, () => false);

  useEffect(() => {
    const element = container.current;
    const frameImage = frameRef.current;

    if (!allowed || element === null || frameImage === null) {
      return;
    }

    let active = true;
    let visible = true;
    let frameIndex = 0;
    let ready = false;
    let timer: ReturnType<typeof setInterval> | undefined;

    const draw = () => {
      const src = FRAMES[frameIndex];

      if (src !== undefined && frameImage.getAttribute("src") !== src) {
        frameImage.src = src;
      }
    };

    const stop = () => {
      if (timer !== undefined) {
        clearInterval(timer);
        timer = undefined;
      }
    };

    const sync = () => {
      if (!active || !ready || !visible || document.hidden) {
        stop();

        return;
      }

      draw();

      if (timer === undefined) {
        timer = setInterval(() => {
          if (!ready || !visible || document.hidden) {
            stop();

            return;
          }

          frameIndex = (frameIndex + 1) % FRAMES.length;
          draw();
        }, FRAME_MS);
      }
    };

    const resume = () => {
      stop();
      sync();
    };

    const observer =
      "IntersectionObserver" in window
        ? new IntersectionObserver(([entry]) => {
            visible = entry?.isIntersecting ?? false;
            sync();
          })
        : null;

    observer?.observe(element);
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("focus", resume);
    window.addEventListener("pageshow", resume);

    void loadSequence().then((loaded) => {
      if (!active || loaded === null) {
        return;
      }

      ready = true;
      sync();
    });

    return () => {
      active = false;
      stop();
      observer?.disconnect();
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("focus", resume);
      window.removeEventListener("pageshow", resume);
    };
  }, [allowed]);

  return (
    <div ref={container} className="absolute inset-0">
      <picture>
        <source media="(min-width: 768px)" srcSet={FRAMES[0]} />
        <img
          src={EMPTY_IMAGE}
          alt=""
          aria-hidden
          width={SIGN_IN_DITHER.width}
          height={SIGN_IN_DITHER.height}
          decoding="sync"
          className="absolute inset-0 size-full object-cover"
        />
      </picture>
      {allowed && (
        <img
          ref={frameRef}
          src={FRAMES[0]}
          alt=""
          aria-hidden
          width={SIGN_IN_DITHER.width}
          height={SIGN_IN_DITHER.height}
          decoding="sync"
          className="absolute inset-0 size-full object-cover"
        />
      )}
    </div>
  );
}
