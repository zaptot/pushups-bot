import { applyJackpot } from './jackpot';
import { points, refreshBalance, spend } from './wallet';
import { request, type SlotsResult } from './api';
import { el, errorText, stakeError, stakeField, stakeMax, stakeMin, type Cleanup } from './dom';

const face: Record<string, string> = {
  seven: '7',
  bar: 'BAR',
  bell: '🔔',
  plum: '🍇',
  cherry: '🍒',
  lemon: '🍋',
};

const filler = ['lemon', 'lemon', 'lemon', 'cherry', 'cherry', 'plum', 'plum', 'bell', 'bar'];

const pays: [string, string, string][] = [
  ['🍒', 'первый барабан', 'x2'],
  ['🍒🍒', 'два слева', 'x6'],
  ['🍒🍒🍒', 'вишни', 'x15'],
  ['🍇🍇🍇', 'сливы', 'x25'],
  ['🔔🔔🔔', 'колокола', 'x50'],
  ['BAR', 'три', 'x150'],
  ['7', 'три', 'x100'],
  ['🍋', 'не платит', ''],
];

const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

const cell = (symbol: string): HTMLDivElement => el('div', `reel-cell ${symbol}`, face[symbol] ?? '');

const pick = (): string => filler[Math.floor(Math.random() * filler.length)] ?? 'lemon';

const nearSymbol = new Set(['seven', 'bar', 'bell', 'cherry']);

const winTier = (mult: number, payout: number): '' | 'win' | 'big' | 'mega' => {
  if (mult <= 0 || payout <= 0) {
    return '';
  }
  let tier: 'win' | 'big' | 'mega' = mult >= 50 ? 'mega' : mult >= 15 ? 'big' : 'win';
  if (payout >= 2000) {
    tier = 'mega';
  } else if (payout >= 400 && tier === 'win') {
    tier = 'big';
  }
  return tier;
};

const windowCells = (strip: HTMLElement): HTMLElement[] => [...strip.children].slice(-3) as HTMLElement[];

export function mountSlots(root: HTMLElement, minStake = stakeMin): Cleanup {
  let disposed = false;
  const stops = new Set<() => void>();

  const idle = [
    ['lemon', 'cherry', 'lemon'],
    ['lemon', 'bar', 'lemon'],
    ['lemon', 'seven', 'lemon'],
  ];
  const strips = idle.map((symbols) => {
    const strip = el('div', 'reel-strip');
    strip.append(...symbols.map(cell));
    return strip;
  });
  const reels = el('div', 'slots-reels');
  for (const strip of strips) {
    const reel = el('div', 'reel');
    reel.append(strip);
    reels.append(reel);
  }
  reels.append(el('div', 'slots-line'));
  const why = el('p', 'slots-why');
  const machine = el('div', 'slots-machine');
  machine.append(reels, why);

  const table = el('div', 'slot-pays');
  for (const [icons, name, mult] of pays) {
    const row = el('div', 'slot-pay-row');
    row.append(el('span', 'slot-icons', icons), el('span', 'slot-name', name), el('span', 'slot-pay', mult));
    table.append(row);
  }

  const stake = stakeField(minStake < stakeMin ? minStake : 20, minStake);
  const stakeHint = minStake < stakeMin ? `Ставка — от ${minStake} до ${stakeMax} поинтов` : stakeError;
  const spin = el('button', 'primary', 'Крутить');
  const status = el('p', 'status', 'Линия по центру');

  const showResult = (res: SlotsResult): void => {
    machine.classList.remove('win', 'big', 'mega');
    const tier = winTier(res.multiplier, res.payout);
    if (tier && res.line) {
      machine.classList.add(tier);
      why.textContent = `${res.line} · x${res.multiplier}`;
      const hits = new Set(res.hits ?? []);
      strips.forEach((strip, i) => {
        const [, mid] = windowCells(strip);
        mid?.classList.toggle('hit', hits.has(i));
      });
      return;
    }
    why.textContent = '';
    strips.forEach((strip, reel) => {
      const [above, mid, below] = windowCells(strip);
      const mark = (cell: HTMLElement | undefined, place: 'above' | 'below'): void => {
        if (!cell || !mid) {
          return;
        }
        const symbol = [...nearSymbol].find((name) => cell.classList.contains(name));
        const close = symbol === 'seven' || symbol === 'bar' || symbol === 'bell' || (symbol === 'cherry' && reel === 0);
        const show = close && !mid.classList.contains(symbol ?? '');
        cell.classList.toggle('near', show);
        cell.classList.toggle(place, show);
      };
      mark(above, 'above');
      mark(below, 'below');
    });
  };

  const land = (strip: HTMLElement, final: string[], ms: number): Promise<void> => {
    const symbols = Array.from({ length: 16 }, pick).concat(final);
    strip.replaceChildren(...symbols.map(cell));
    strip.style.transition = 'none';
    strip.style.transform = 'translateY(0)';
    const cellH = Number.parseFloat(getComputedStyle(reels).getPropertyValue('--cell'));
    const step = Number.isFinite(cellH) && cellH > 0 ? cellH : 72;
    const y = (symbols.length - 3) * step;
    if (reduced || !(cellH > 0)) {
      strip.style.transform = `translateY(-${y}px)`;
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      let settled = false;
      let timer = 0;
      const done = (): void => {
        if (settled) {
          return;
        }
        settled = true;
        window.clearTimeout(timer);
        stops.delete(done);
        strip.removeEventListener('transitionend', onEnd);
        strip.style.transition = 'none';
        strip.style.transform = `translateY(-${y}px)`;
        resolve();
      };
      const onEnd = (event: TransitionEvent): void => {
        if (event.target === strip && event.propertyName === 'transform') {
          done();
        }
      };
      timer = window.setTimeout(done, ms + 80);
      stops.add(done);
      strip.addEventListener('transitionend', onEnd);
      requestAnimationFrame(() => {
        if (settled) {
          return;
        }
        strip.style.transition = `transform ${ms}ms cubic-bezier(.12, .75, .16, 1)`;
        strip.style.transform = `translateY(-${y}px)`;
      });
    });
  };

  const play = async (): Promise<void> => {
    const amount = stake.read();
    if (amount === null) {
      status.textContent = stakeHint;
      return;
    }
    spin.disabled = true;
    status.textContent = 'Крутятся…';
    machine.classList.remove('win', 'big', 'mega');
    why.textContent = '';
    try {
      const res = await request<SlotsResult>('POST', '/slots', { id: crypto.randomUUID(), stake: amount });
      console.log({ slots: res });
      spend(amount);
      if (!disposed) {
        await Promise.all(strips.map((strip, i) => land(strip, res.reels[i] ?? [], 700 + i * 250)));
      }
      applyJackpot(res.jackpot);
      if (!disposed) {
        showResult(res);
        status.textContent = res.payout > 0 ? `${points(res.payout)}` : 'Мимо';
      }
      void refreshBalance();
    } catch (e) {
      if (!disposed) {
        status.textContent = errorText(e);
      }
    } finally {
      if (!disposed) {
        spin.disabled = false;
      }
    }
  };

  spin.addEventListener('click', () => {
    void play();
  });

  const controls = el('div', 'controls');
  controls.append(stake.row, table, spin, status);
  const layout = el('section', 'game slots');
  layout.append(machine, controls);
  root.append(layout);

  return () => {
    disposed = true;
    for (const stop of stops) {
      stop();
    }
    stops.clear();
  };
}
