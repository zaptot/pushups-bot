import { request, type SportBet, type SportEvent, type SportOutcome, type SportsBoard } from './api';
import { el, errorText, stakeMax, stakeMin, type Cleanup } from './dom';
import { hideOverlay, showOverlay } from './overlay';
import { points, setBalance } from './wallet';

const statusText: Record<SportBet['status'], string> = {
  open: 'открыта',
  won: 'выиграла',
  lost: 'проиграла',
  void: 'возврат',
};

const sportOrder = ['epl', 'ucl', 'nba', 'cs2', 'dota2', 'lol'] as const;

const sportName: Record<string, string> = {
  epl: 'АПЛ',
  ucl: 'Лига чемпионов',
  nba: 'НБА',
  cs2: 'CS2',
  dota2: 'Dota 2',
  lol: 'LoL',
};

type Tab = 'line' | 'mine';

const when = (iso: string): string => {
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) {
    return '';
  }
  return t.toLocaleString('ru', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
};

const labelOf = (sport: string): string => sportName[sport] ?? sport;

type Drift = '' | 'up' | 'down';

const keyOf = (eventId: string, outcome: SportOutcome): string =>
  `${eventId}\u001f${outcome.conditionId}\u001f${outcome.label}`;

const centsOf = (odds: number): number => Math.round(odds * 100);

const withDrift = (base: string, dir: Drift): string => (dir === '' ? base : `${base} ${dir}`);

export function mountSports(root: HTMLElement, minStake = stakeMin): Cleanup {
  let disposed = false;
  let board: SportsBoard = { events: [], bets: [] };
  let query = '';
  let sport = '';
  let tab: Tab = 'line';
  let draft = String(minStake < stakeMin ? minStake : 20);
  let seen = new Map<string, number>();
  let moved = new Map<string, Drift>();
  let seenBet = new Map<string, SportBet['status']>();
  let betDrift = new Map<string, Drift>();
  const stakeHint = `Ставка — от ${minStake} до ${stakeMax} поинтов`;

  const drift = (eventId: string, outcome: SportOutcome): Drift => moved.get(keyOf(eventId, outcome)) ?? '';

  const absorb = (next: SportsBoard): void => {
    const nextSeen = new Map<string, number>();
    const nextMoved = new Map<string, Drift>();
    for (const event of next.events) {
      for (const outcome of event.outcomes) {
        const key = keyOf(event.id, outcome);
        const now = centsOf(outcome.odds);
        const prev = seen.get(key);
        if (prev !== undefined && prev !== now) {
          nextMoved.set(key, now > prev ? 'up' : 'down');
        }
        nextSeen.set(key, now);
      }
    }
    seen = nextSeen;
    moved = nextMoved;
    const nextBet = new Map<string, SportBet['status']>();
    const nextDrift = new Map<string, Drift>();
    for (const bet of next.bets) {
      const prev = seenBet.get(bet.eventId);
      if (prev !== undefined && prev !== bet.status) {
        if (bet.status === 'won') {
          nextDrift.set(bet.eventId, 'up');
        } else if (bet.status === 'lost') {
          nextDrift.set(bet.eventId, 'down');
        }
      }
      nextBet.set(bet.eventId, bet.status);
    }
    seenBet = nextBet;
    betDrift = nextDrift;
  };

  const betFlash = (): Drift => {
    let dir: Drift = '';
    for (const item of betDrift.values()) {
      if (item === 'up') {
        return 'up';
      }
      if (item === 'down') {
        dir = 'down';
      }
    }
    return dir;
  };

  const stakeOf = (button: HTMLElement): HTMLInputElement | null => {
    const input = button.closest('.sport-dialog')?.querySelector('input.stake');
    return input instanceof HTMLInputElement ? input : null;
  };

  const paintPay = (button: HTMLButtonElement): void => {
    const pay = button.querySelector('.sport-pay');
    if (!(pay instanceof HTMLElement)) {
      return;
    }
    const odds = Number(button.dataset.odds);
    const amount = Number.isFinite(odds) ? readStake(stakeOf(button)) : null;
    if (amount === null) {
      pay.textContent = '';
      pay.classList.remove('up', 'down');
      delete pay.dataset.value;
      return;
    }
    const next = Math.round(amount * odds);
    const prev = pay.dataset.value === undefined ? null : Number(pay.dataset.value);
    pay.textContent = `+${next}`;
    pay.classList.remove('up', 'down');
    if (prev !== null && prev !== next) {
      void pay.offsetWidth;
      pay.classList.add(next > prev ? 'up' : 'down');
    }
    pay.dataset.value = String(next);
  };

  const status = el('p', 'sport-note');
  const tabs = el('div', 'sport-tabs');
  const search = el('input', 'sport-search');
  search.type = 'search';
  search.placeholder = 'Поиск матча';
  search.addEventListener('input', () => {
    query = search.value.trim().toLowerCase();
    paint();
  });
  const filters = el('div', 'sport-filters');
  const events = el('div', 'sports-events');
  const line = el('div', 'sports-line');
  line.append(search, filters, events);
  const mine = el('div', 'sports-mine hidden');
  const page = el('section', 'sports-page');
  page.append(tabs, status, line, mine);
  root.append(page);

  const readStake = (input: HTMLInputElement | null): number | null => {
    if (!input) {
      return null;
    }
    const n = Number(input.value);
    return Number.isInteger(n) && n >= minStake && n <= stakeMax ? n : null;
  };

  const paint = (): void => {
    const present = new Set(board.events.map((event) => event.sport).filter((code) => code !== ''));
    if (sport !== '' && !present.has(sport)) {
      sport = '';
    }
    filters.replaceChildren();
    const chips = board.events.length === 0 ? [] : ['', ...sportOrder.filter((code) => present.has(code))];
    for (const code of chips) {
      const chip = el('button', sport === code ? 'sport-chip on' : 'sport-chip', code === '' ? 'Все' : labelOf(code));
      chip.type = 'button';
      chip.addEventListener('click', () => {
        sport = code;
        paint();
      });
      filters.append(chip);
    }
    const needle = query;
    const shown = board.events.filter((event) => {
      if (sport !== '' && event.sport !== sport) {
        return false;
      }
      if (needle === '') {
        return true;
      }
      const hay = `${event.title} ${event.outcomes.map((outcome) => outcome.label).join(' ')}`.toLowerCase();
      return hay.includes(needle);
    });
    events.replaceChildren();
    if (board.events.length === 0) {
      events.append(empty('Сейчас нет матчей, которые ещё не начались'));
    } else if (shown.length === 0) {
      events.append(empty('Ничего не нашлось'));
    }
    const taken = new Set(board.bets.map((bet) => bet.eventId));
    for (const event of shown) {
      events.append(eventRow(event, taken.has(event.id), drift, () => openEvent(event, taken.has(event.id))));
    }
    mine.replaceChildren();
    if (board.bets.length === 0) {
      mine.append(empty('Ставок пока нет'));
    }
    for (const bet of board.bets) {
      mine.append(betRow(bet, betDrift.get(bet.eventId) ?? ''));
    }
    line.classList.toggle('hidden', tab !== 'line');
    mine.classList.toggle('hidden', tab !== 'mine');
    tabs.replaceChildren();
    for (const item of [
      ['line', 'Линия'],
      ['mine', 'Мои ставки'],
    ] as const) {
      const mineDir: Drift = item[0] === 'mine' && tab !== 'mine' ? betFlash() : '';
      const button = el('button', withDrift(tab === item[0] ? 'sport-tab on' : 'sport-tab', mineDir));
      button.type = 'button';
      button.append(item[1]);
      if (item[0] === 'mine' && board.bets.length > 0) {
        button.append(el('span', 'sport-count', String(board.bets.length)));
      }
      button.addEventListener('click', () => {
        tab = item[0];
        paint();
      });
      tabs.append(button);
    }
  };

  const load = (): void => {
    if (disposed) {
      return;
    }
    request<SportsBoard>('GET', '/sports')
      .then((next) => {
        console.log({ sports: next });
        if (!disposed) {
          absorb(next);
          board = next;
          paint();
          syncOpen();
        }
      })
      .catch((e: unknown) => {
        if (!disposed) {
          status.classList.remove('up');
          status.classList.add('down');
          status.textContent = errorText(e);
        }
      });
  };

  const openEvent = (event: SportEvent, taken: boolean): void => {
    const box = el('div', 'sport-dialog');
    box.addEventListener('click', (e) => e.stopPropagation());
    const kicker = el('div', 'sport-kicker');
    kicker.append(el('span', 'sport-league', labelOf(event.sport)), el('span', 'sport-when', when(event.start)));
    const stake = el('input', 'stake');
    stake.type = 'number';
    stake.min = String(minStake);
    stake.max = String(stakeMax);
    stake.value = draft;
    stake.addEventListener('input', () => {
      draft = stake.value;
      for (const button of picks.querySelectorAll<HTMLButtonElement>('.sport-pick')) {
        paintPay(button);
      }
    });
    const stakeRow = el('label', 'sports-stake', 'Ставка, поинтов');
    stakeRow.append(stake);
    const note = el('p', 'sport-note', taken ? 'Ставка на этот матч уже есть' : stakeHint);
    const picks = el('div', 'sport-picks');
    picks.dataset.event = event.id;
    for (const outcome of event.outcomes) {
      const dir = drift(event.id, outcome);
      const button = el('button', withDrift('sport-pick', dir));
      button.type = 'button';
      button.dataset.key = keyOf(event.id, outcome);
      button.dataset.odds = String(outcome.odds);
      const nums = el('span', 'sport-pick-nums');
      nums.append(el('span', withDrift('sport-odd-x', dir), `x${outcome.odds.toFixed(2)}`), el('span', 'sport-pay'));
      button.append(el('span', 'sport-odd-name', outcome.label), nums);
      button.disabled = taken;
      button.addEventListener('click', () => {
        const amount = readStake(stake);
        if (amount === null) {
          note.classList.remove('down');
          void note.offsetWidth;
          note.classList.add('down');
          note.textContent = stakeHint;
          return;
        }
        const fresh = board.events.find((item) => item.id === event.id) ?? event;
        const live = fresh.outcomes.find((item) => keyOf(fresh.id, item) === button.dataset.key) ?? outcome;
        hideOverlay();
        openConfirm(fresh, live, amount);
      });
      picks.append(button);
    }
    box.append(kicker, el('h2', 'sport-title', event.title), stakeRow, picks, note);
    for (const button of picks.querySelectorAll<HTMLButtonElement>('.sport-pick')) {
      paintPay(button);
    }
    showOverlay('sport-modal', event.title, [box], stake);
  };

  const openConfirm = (event: SportEvent, outcome: SportOutcome, amount: number): void => {
    const box = el('div', 'sport-dialog');
    box.addEventListener('click', (e) => e.stopPropagation());
    const payout = Math.round(amount * outcome.odds);
    const sheet = el('div', 'sport-sheet');
    sheet.append(
      fact('Матч', event.title),
      fact('Исход', `${outcome.label} · x${outcome.odds.toFixed(2)}`),
      fact('Ставка', points(amount)),
      fact('Выплата', points(payout)),
    );
    sheet.lastElementChild?.classList.add('sport-sheet-pay');
    box.append(el('h2', 'sport-title', 'Подтвердить ставку'), sheet);
    const note = el('p', 'sport-note');
    const actions = el('div', 'sport-actions');
    const back = el('button', 'sport-back', 'Назад');
    back.type = 'button';
    const ok = el('button', 'primary', 'Поставить');
    ok.type = 'button';
    back.addEventListener('click', () => {
      hideOverlay();
      const fresh = board.events.find((item) => item.id === event.id) ?? event;
      openEvent(fresh, board.bets.some((bet) => bet.eventId === fresh.id));
    });
    ok.addEventListener('click', () => {
      ok.disabled = true;
      back.disabled = true;
      void request<{ balance: number; bet: SportBet }>('POST', '/sports/bet', {
        id: crypto.randomUUID(),
        stake: amount,
        odds: outcome.odds,
        eventId: event.id,
        conditionId: outcome.conditionId,
        outcome: outcome.label,
      })
        .then((res) => {
          console.log({ bet: res });
          if (disposed) {
            return;
          }
          setBalance(res.balance);
          status.classList.remove('down');
          status.classList.add('up');
          status.textContent = `Принято: ${res.bet.outcome} · x${res.bet.odds.toFixed(2)}`;
          hideOverlay();
          load();
        })
        .catch((e: unknown) => {
          note.classList.remove('down');
          void note.offsetWidth;
          note.classList.add('down');
          note.textContent = errorText(e);
          ok.disabled = false;
          back.disabled = false;
          load();
        });
    });
    actions.append(back, ok);
    box.append(note, actions);
    showOverlay('sport-modal', 'Подтвердить ставку', [box], ok);
  };

  const syncOpen = (): void => {
    const picks = document.querySelector('.sport-modal .sport-picks');
    if (!(picks instanceof HTMLElement)) {
      return;
    }
    const note = picks.parentElement?.querySelector('.sport-note');
    const event = board.events.find((item) => item.id === picks.dataset.event);
    if (!event) {
      if (note instanceof HTMLElement) {
        note.classList.remove('up');
        note.classList.add('down');
        note.textContent = 'Матч уже недоступен';
      }
      for (const button of picks.querySelectorAll<HTMLButtonElement>('.sport-pick')) {
        button.disabled = true;
      }
      return;
    }
    for (const button of picks.querySelectorAll<HTMLButtonElement>('.sport-pick')) {
      const outcome = event.outcomes.find((item) => keyOf(event.id, item) === button.dataset.key);
      const node = button.querySelector('.sport-odd-x');
      if (!outcome || !(node instanceof HTMLElement)) {
        button.disabled = true;
        continue;
      }
      button.dataset.odds = String(outcome.odds);
      const dir = drift(event.id, outcome);
      node.textContent = `x${outcome.odds.toFixed(2)}`;
      node.classList.remove('up', 'down');
      button.classList.remove('up', 'down');
      if (dir !== '') {
        void node.offsetWidth;
        node.classList.add(dir);
        button.classList.add(dir);
      }
      paintPay(button);
    }
  };

  load();
  const timer = setInterval(load, 10000);
  return () => {
    disposed = true;
    clearInterval(timer);
    hideOverlay();
  };
}

function eventRow(
  event: SportEvent,
  taken: boolean,
  drift: (eventId: string, outcome: SportOutcome) => Drift,
  open: () => void,
): HTMLButtonElement {
  const card = el('button', taken ? 'sport-event is-taken' : 'sport-event');
  card.type = 'button';
  const kicker = el('div', 'sport-kicker');
  const side = el('span', 'sport-kicker-side');
  side.append(el('span', 'sport-league', labelOf(event.sport)));
  if (taken) {
    side.append(el('span', 'sport-badge open', 'ставка есть'));
  }
  kicker.append(side, el('span', 'sport-when', when(event.start)));
  const odds = el('div', 'sport-odds');
  for (const outcome of event.outcomes) {
    const dir = drift(event.id, outcome);
    const chip = el('span', withDrift('sport-odd', dir));
    chip.append(el('span', 'sport-odd-name', outcome.label), el('span', withDrift('sport-odd-x', dir), `x${outcome.odds.toFixed(2)}`));
    odds.append(chip);
  }
  card.append(kicker, el('span', 'sport-title', event.title), odds);
  card.addEventListener('click', open);
  return card;
}

function empty(text: string): HTMLElement {
  return el('p', 'sport-empty', text);
}

function betRow(bet: SportBet, dir: Drift): HTMLElement {
  const row = el('article', withDrift('sport-ticket', dir));
  const head = el('div', 'sport-head');
  const badge = el('span', `sport-badge ${bet.status}`, statusText[bet.status]);
  if (bet.status === 'won') {
    badge.textContent = `${statusText.won} ${points(bet.payout)}`;
  }
  head.append(el('span', 'sport-title', bet.title), badge);
  const facts = el('div', 'sport-facts');
  facts.append(stat('Исход', bet.outcome), stat('Кэф', `x${bet.odds.toFixed(2)}`), stat('Ставка', points(bet.stake)));
  row.append(head, facts);
  return row;
}

function fact(label: string, value: string): HTMLElement {
  const row = el('div', 'sport-sheet-row');
  row.append(el('span', '', label), el('strong', '', value));
  return row;
}

function stat(label: string, value: string): HTMLElement {
  const cell = el('div', 'sport-fact');
  cell.append(el('span', '', label), el('strong', '', value));
  return cell;
}
