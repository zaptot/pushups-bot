import { request, type SportBet, type SportEvent, type SportOutcome, type SportsBoard } from './api';
import { el, errorText, stakeMax, stakeMin, type Cleanup } from './dom';
import { points, setBalance } from './wallet';

const statusText: Record<SportBet['status'], string> = {
  open: 'открыта',
  won: 'выиграла',
  lost: 'проиграла',
  void: 'возврат',
};

const when = (iso: string): string => {
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) {
    return '';
  }
  return t.toLocaleString('ru', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
};

export function mountSports(root: HTMLElement, minStake = stakeMin): Cleanup {
  let disposed = false;
  const stake = el('input', 'stake');
  stake.type = 'number';
  stake.min = String(minStake);
  stake.max = String(stakeMax);
  stake.value = String(minStake < stakeMin ? minStake : 20);
  const stakeRow = el('label', 'sports-stake', 'Ставка, поинтов');
  stakeRow.append(stake);
  const status = el('p', 'status', 'Кэф фиксируется в момент ставки');
  const events = el('div', 'sports-events');
  const mine = el('div', 'sports-mine');
  const page = el('section', 'sports-page');
  page.append(stakeRow, status, events, mine);
  root.append(page);

  const readStake = (): number | null => {
    const n = Number(stake.value);
    return Number.isInteger(n) && n >= minStake && n <= stakeMax ? n : null;
  };

  const paint = (board: SportsBoard): void => {
    events.replaceChildren();
    mine.replaceChildren();
    if (board.events.length === 0) {
      events.append(el('p', 'status', 'Сейчас нет матчей, которые ещё не начались'));
    }
    const taken = new Set(board.bets.map((bet) => bet.eventId));
    for (const event of board.events) {
      events.append(eventCard(event, taken.has(event.id), readStake, status, () => void load(), minStake));
    }
    if (board.bets.length > 0) {
      mine.append(el('h2', 'sport-title', 'Мои ставки'));
      for (const bet of board.bets) {
        mine.append(betRow(bet));
      }
    }
  };

  const load = (): void => {
    if (disposed) {
      return;
    }
    request<SportsBoard>('GET', '/sports')
      .then((board) => {
        console.log({ sports: board });
        if (!disposed) {
          paint(board);
        }
      })
      .catch((e: unknown) => {
        if (!disposed) {
          status.textContent = errorText(e);
        }
      });
  };

  load();
  return () => {
    disposed = true;
  };
}

function eventCard(
  event: SportEvent,
  taken: boolean,
  readStake: () => number | null,
  status: HTMLParagraphElement,
  reload: () => void,
  minStake: number,
): HTMLElement {
  const card = el('article', 'sport-event');
  const head = el('div', 'sport-head');
  head.append(el('span', 'sport-title', event.title), el('span', 'sport-when', when(event.start)));
  const picks = el('div', 'sport-picks');
  for (const outcome of event.outcomes) {
    const button = el('button', 'sport-pick', `${outcome.label} · x${outcome.odds.toFixed(2)}`);
    button.type = 'button';
    button.disabled = taken;
    button.addEventListener('click', () => {
      void place(event, outcome, readStake, status, picks, reload, minStake);
    });
    picks.append(button);
  }
  card.append(head, picks);
  return card;
}

async function place(
  event: SportEvent,
  outcome: SportOutcome,
  readStake: () => number | null,
  status: HTMLParagraphElement,
  picks: HTMLElement,
  reload: () => void,
  minStake: number,
): Promise<void> {
  const amount = readStake();
  if (amount === null) {
    status.textContent = `Ставка — от ${minStake} до ${stakeMax} поинтов`;
    return;
  }
  for (const button of picks.querySelectorAll('button')) {
    button.disabled = true;
  }
  try {
    const res = await request<{ balance: number; bet: SportBet }>('POST', '/sports/bet', {
      id: crypto.randomUUID(),
      stake: amount,
      eventId: event.id,
      conditionId: outcome.conditionId,
      outcome: outcome.label,
    });
    console.log({ bet: res });
    setBalance(res.balance);
    status.textContent = `Принято: ${res.bet.outcome} · x${res.bet.odds.toFixed(2)}`;
    reload();
  } catch (e) {
    status.textContent = errorText(e);
    for (const button of picks.querySelectorAll('button')) {
      button.disabled = false;
    }
  }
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
