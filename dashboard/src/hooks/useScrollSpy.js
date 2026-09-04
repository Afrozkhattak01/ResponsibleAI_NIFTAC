import { useEffect, useRef, useState } from "react";

// Height of the sticky top nav (58px) plus a little breathing room, so a
// heading counts as "current" the moment it clears the bar rather than when it
// touches the viewport edge underneath it.
const NAV_OFFSET = 86;

/**
 * Tracks which section is currently under the sticky nav.
 *
 * Two cases a naive "first element intersecting the viewport" spy gets wrong,
 * both handled here:
 *
 *   1. The last section is often shorter than the viewport, so its top never
 *      reaches the nav — it would never activate. Hitting the bottom of the
 *      page therefore forces the final id.
 *   2. Several sections can be on screen at once. Rather than picking the first
 *      visible one, we take the *last* whose top has passed the nav, which is
 *      the one actually being read.
 *
 * @param {string[]} ids  section element ids, in document order
 * @returns {[string, (id: string) => void, React.RefObject]}
 */
export default function useScrollSpy(ids) {
  const [active, setActive] = useState(ids[0]);
  const refs = useRef({});
  // Freed on the next scroll; keeps a click from being overridden mid-flight by
  // the smooth-scroll animation passing over intermediate sections.
  const lockedRef = useRef(null);

  useEffect(() => {
    if (!ids.length) return undefined;
    let frame = null;

    function measure() {
      frame = null;

      const doc = document.documentElement;
      const atBottom = window.innerHeight + window.scrollY >= doc.scrollHeight - 2;
      if (atBottom) {
        lockedRef.current = null;
        setActive(ids[ids.length - 1]);
        return;
      }

      let current = ids[0];
      for (const id of ids) {
        const el = refs.current[id];
        if (el && el.getBoundingClientRect().top <= NAV_OFFSET) current = id;
      }

      if (lockedRef.current) {
        if (lockedRef.current === current) lockedRef.current = null;
        return;
      }
      setActive(current);
    }

    function onScroll() {
      if (frame === null) frame = requestAnimationFrame(measure);
    }

    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll);
    measure();

    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
      if (frame !== null) cancelAnimationFrame(frame);
    };
  }, [ids]);

  function goTo(id) {
    const el = refs.current[id];
    if (!el) return;
    lockedRef.current = id;
    setActive(id);
    el.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  return [active, goTo, refs];
}
