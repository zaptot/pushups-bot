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

const sportOrder = ['epl', 'ucl', 'nba', 'cs2', 'lol'] as const;

const sportName: Record<string, string> = {
  epl: 'АПЛ',
  ucl: 'Лига чемпионов',
  nba: 'НБА',
  cs2: 'CS2',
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

export function mountSports(root: HTMLElement, minStake = stakeMin): Cleanup {
  let disposed = false;
  let board: SportsBoard = { events: [], bets: [] };
  let query = '';
  let sport = '';
  let tab: Tab = 'line';
  let draft = String(minStake < stakeMin ? minStake : 20);
  const stakeHint = `Ставка — от ${minStake} до ${stakeMax} поинтов`;

  const status = el('p', 'status', 'Кэф приходит сразу и фиксируется только в момент ставки');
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

  const readStake = (input: HTMLInputElement): number | null => {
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
      events.append(el('p', 'status', 'Сейчас нет матчей, которые ещё не начались'));
    } else if (shown.length === 0) {
      events.append(el('p', 'status', 'Ничего не нашлось'));
    }
    const taken = new Set(board.bets.map((bet) => bet.eventId));
    for (const event of shown) {
      events.append(eventRow(event, taken.has(event.id), () => openEvent(event, taken.has(event.id))));
    }
    mine.replaceChildren();
    if (board.bets.length === 0) {
      mine.append(el('p', 'status', 'Ставок пока нет'));
    }
    for (const bet of board.bets) {
      mine.append(betRow(bet));
    }
    line.classList.toggle('hidden', tab !== 'line');
    mine.classList.toggle('hidden', tab !== 'mine');
    tabs.replaceChildren();
    for (const item of [
      ['line', 'Линия'],
      ['mine', 'Мои ставки'],
    ] as const) {
      const button = el('button', tab === item[0] ? 'sport-chip on' : 'sport-chip', item[1]);
      button.type = 'button';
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
          board = next;
          paint();
        }
      })
      .catch((e: unknown) => {
        if (!disposed) {
          status.textContent = errorText(e);
        }
      });
  };

  const openEvent = (event: SportEvent, taken: boolean): void => {
    const box = el('div', 'sport-dialog');
    box.addEventListener('click', (e) => e.stopPropagation());
    const head = el('div', 'sport-head');
    head.append(el('span', 'sport-title', event.title), el('span', 'sport-when', when(event.start)));
    const stake = el('input', 'stake');
    stake.type = 'number';
    stake.min = String(minStake);
    stake.max = String(stakeMax);
    stake.value = draft;
    stake.addEventListener('input', () => {
      draft = stake.value;
    });
    const stakeRow = el('label', 'sports-stake', 'Ставка, поинтов');
    stakeRow.append(stake);
    const note = el('p', 'status', taken ? 'Ставка на этот матч уже есть' : stakeHint);
    const picks = el('div', 'sport-picks');
    for (const outcome of event.outcomes) {
      const button = el('button', 'sport-pick', `${outcome.label} · x${outcome.odds.toFixed(2)}`);
      button.type = 'button';
      button.disabled = taken;
      button.addEventListener('click', () => {
        const amount = readStake(stake);
        if (amount === null) {
          note.textContent = stakeHint;
          return;
        }
        hideOverlay();
        openConfirm(event, outcome, amount);
      });
      picks.append(button);
    }
    box.append(head, stakeRow, picks, note);
    showOverlay('sport-modal', event.title, [box], stake);
  };

  const openConfirm = (event: SportEvent, outcome: SportOutcome, amount: number): void => {
    const box = el('div', 'sport-dialog');
    box.addEventListener('click', (e) => e.stopPropagation());
    const payout = Math.round(amount * outcome.odds);
    box.append(
      el('h2', 'sport-title', 'Подтвердить ставку'),
      el('p', 'sport-meta', event.title),
      el('p', 'status', `${outcome.label} · x${outcome.odds.toFixed(2)}`),
      el('p', 'status', `${points(amount)} → выплата ${points(payout)}`),
    );
    const note = el('p', 'status', '');
    const actions = el('div', 'sport-actions');
    const back = el('button', 'sport-pick', 'Назад');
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
          status.textContent = `Принято: ${res.bet.outcome} · x${res.bet.odds.toFixed(2)}`;
          hideOverlay();
          load();
        })
        .catch((e: unknown) => {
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

  load();
  const timer = setInterval(load, 10000);
  return () => {
    disposed = true;
    clearInterval(timer);
    hideOverlay();
  };
}

function eventRow(event: SportEvent, taken: boolean, open: () => void): HTMLButtonElement {
  const card = el('button', 'sport-event sport-open');
  card.type = 'button';
  const head = el('div', 'sport-head');
  head.append(el('span', 'sport-title', event.title), el('span', 'sport-when', when(event.start)));
  const meta = el('span', 'sport-meta', taken ? 'Ставка уже есть' : labelOf(event.sport));
  card.append(head, meta);
  card.addEventListener('click', open);
  return card;
}

function betRow(bet: SportBet): HTMLElement {
  const row = el('div', 'sport-row');
  const text = el('span', 'sport-meta', `${bet.title}: ${bet.outcome} · x${bet.odds.toFixed(2)} · ${points(bet.stake)}`);
  const mark = el('span', bet.status === 'won' ? 'sport-won' : bet.status === 'lost' ? 'sport-lost' : 'sport-meta', statusText[bet.status]);
  if (bet.status === 'won') {
    mark.textContent = `${statusText.won} ${points(bet.payout)}`;
  }
  row.append(text, mark);
  return row;
}
