import React, { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { AGRIBOT_GUIDE_EVENT, GUIDES } from '../../utils/guides';
import type { Guide } from '../../utils/guides';

interface Box {
  top: number;
  left: number;
  width: number;
  height: number;
}

const FIND_FOR_MS = 3000;
const PAD = 6;

const boxOf = (el: Element): Box => {
  const r = el.getBoundingClientRect();
  return { top: r.top, left: r.left, width: r.width, height: r.height };
};

/** On screen and not hidden (a menu that is off-canvas on a phone counts as not there). */
const onScreen = (el: Element): boolean => {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && r.right > 0 && r.left < window.innerWidth && r.bottom > 0 && r.top < window.innerHeight;
};

const same = (a: Box | null, b: Box | null): boolean => !!a && !!b && a.top === b.top && a.left === b.left && a.width === b.width && a.height === b.height;

/**
 * Runs an AgriBot guide: one step at a time, highlighting the real button or field and explaining it. It never clicks or types for
 * the person; the overlay does not block the page, so they do each action themselves. A step whose target cannot be found is shown
 * as plain text, so a guide never gets stuck.
 */
export const GuideOverlay: React.FC = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const pathRef = useRef(location.pathname);
  pathRef.current = location.pathname;

  const [guide, setGuide] = useState<Guide | null>(null);
  const [index, setIndex] = useState(0);
  const [box, setBox] = useState<Box | null>(null);
  const [target, setTarget] = useState<Element | null>(null);
  const [notFound, setNotFound] = useState(false);
  const cardRef = useRef<HTMLDivElement>(null);
  const step = guide ? guide.steps[index] : undefined;
  const last = guide ? index === guide.steps.length - 1 : false;

  const close = () => {
    setGuide(null);
    setIndex(0);
    setBox(null);
    setTarget(null);
  };

  useEffect(() => {
    const onStart = (e: Event) => {
      const g = GUIDES[(e as CustomEvent).detail?.id as string];
      if (g) {
        setGuide(g);
        setIndex(0);
      }
    };
    window.addEventListener(AGRIBOT_GUIDE_EVENT, onStart);
    return () => window.removeEventListener(AGRIBOT_GUIDE_EVENT, onStart);
  }, []);

  useEffect(() => {
    if (!guide) return;
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && close();
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [guide]);

  // Entering a step: go to its page if it is not already there.
  useEffect(() => {
    if (step?.route && pathRef.current !== step.route) navigate(step.route);
  }, [guide, index]); // eslint-disable-line react-hooks/exhaustive-deps

  // Find the step's target (it may take a moment to appear after navigation), then follow it while it moves.
  useEffect(() => {
    setBox(null);
    setTarget(null);
    setNotFound(false);
    if (!step) return;
    if (!step.target) {
      setNotFound(true);
      return;
    }
    const selector = step.target;
    const started = Date.now();
    let found: Element | null = null;
    const tick = () => {
      const el = document.querySelector(selector);
      if (el && onScreen(el)) {
        if (el !== found) {
          found = el;
          setTarget(el);
          el.scrollIntoView({ block: 'center', inline: 'nearest' });
        }
        setBox((prev) => {
          const next = boxOf(el);
          return same(prev, next) ? prev : next;
        });
        setNotFound(false);
      } else if (found) {
        found = null; // it went away (the screen changed): fall back to plain text
        setTarget(null);
        setBox(null);
        setNotFound(true);
      } else if (Date.now() - started > FIND_FOR_MS) {
        setNotFound(true);
      }
    };
    tick();
    const timer = setInterval(tick, 150);
    return () => clearInterval(timer);
  }, [guide, index]); // eslint-disable-line react-hooks/exhaustive-deps

  // "Click it" steps move on by themselves when the highlighted element is clicked.
  useEffect(() => {
    if (!guide || !target || step?.advanceOn !== 'click') return;
    const onClick = () => setTimeout(() => setIndex((i) => Math.min(i + 1, guide.steps.length - 1)), 200);
    target.addEventListener('click', onClick, true);
    return () => target.removeEventListener('click', onClick, true);
  }, [guide, target, step]);

  useEffect(() => {
    cardRef.current?.focus({ preventScroll: true });
  }, [guide, index]);

  if (!guide || !step) return null;

  const phone = window.innerWidth <= 640;
  const cardW = Math.min(340, window.innerWidth - 24);
  const style: React.CSSProperties = { position: 'fixed', zIndex: 9001, width: phone ? undefined : cardW };
  if (phone) {
    style.left = 12;
    style.right = 12;
    style.bottom = 'calc(var(--bottomnav-height, 64px) + 12px)';
  } else if (box && !notFound) {
    style.left = Math.max(12, Math.min(box.left, window.innerWidth - cardW - 12));
    if (box.top + box.height + 12 + 230 < window.innerHeight) style.top = box.top + box.height + PAD + 10;
    else style.bottom = window.innerHeight - box.top + PAD + 10;
  } else {
    style.top = '50%';
    style.left = '50%';
    style.transform = 'translate(-50%, -50%)';
  }

  return (
    <>
      {box && !notFound && (
        <div
          aria-hidden="true"
          style={{
            position: 'fixed', zIndex: 9000, pointerEvents: 'none', borderRadius: 12,
            top: box.top - PAD, left: box.left - PAD, width: box.width + PAD * 2, height: box.height + PAD * 2,
            boxShadow: '0 0 0 9999px rgba(15, 23, 42, 0.5), 0 0 0 3px #22C55E',
          }}
        />
      )}
      <div
        ref={cardRef}
        tabIndex={-1}
        role="dialog"
        aria-label={`Guide: ${guide.title}`}
        style={{ ...style, background: 'var(--color-surface, #FFFFFF)', color: 'var(--color-text, #0F172A)', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: 14, boxShadow: '0 12px 32px rgba(0,0,0,0.3)', padding: '14px 16px', outline: 'none' }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, marginBottom: 6 }}>
          <span style={{ fontSize: 11, fontWeight: 800, textTransform: 'uppercase', letterSpacing: 0.4, color: '#166534' }}>
            {guide.title} · Step {index + 1} of {guide.steps.length}
          </span>
          <button type="button" onClick={close} aria-label="Close the guide" style={{ border: 'none', background: 'transparent', cursor: 'pointer', color: 'inherit', fontSize: 16, lineHeight: 1 }}>×</button>
        </div>
        <div style={{ fontSize: 15, fontWeight: 800, marginBottom: 4 }}>{step.title}</div>
        <div role="status" style={{ fontSize: 13.5, lineHeight: 1.5 }}>{step.text}</div>
        {notFound && step.target && <div style={{ fontSize: 12, marginTop: 6, color: '#B45309' }}>I cannot see this on the screen right now. Follow the words above, or press Next.</div>}
        {step.advanceOn === 'click' && !notFound && <div style={{ fontSize: 12, marginTop: 6, color: 'var(--color-text-secondary, #64748B)' }}>Click the highlighted item, or press Next.</div>}
        <div style={{ display: 'flex', gap: 8, marginTop: 12, justifyContent: 'flex-end' }}>
          <button type="button" className="btn btn-secondary" style={{ padding: '5px 12px', fontSize: 13 }} disabled={index === 0} onClick={() => setIndex((i) => Math.max(0, i - 1))}>Back</button>
          {last ? (
            <button type="button" className="btn btn-primary" style={{ padding: '5px 14px', fontSize: 13 }} onClick={close}>Done</button>
          ) : (
            <button type="button" className="btn btn-primary" style={{ padding: '5px 14px', fontSize: 13 }} onClick={() => setIndex((i) => i + 1)}>Next</button>
          )}
        </div>
      </div>
    </>
  );
};
