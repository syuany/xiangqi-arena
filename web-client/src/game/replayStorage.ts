import {
  type AiDifficultyValue,
  type Move,
  type Position,
  type SideValue,
  type VisiblePiece,
} from './types';

export interface ReplayFrame {
  moveNumber: number;
  turn: SideValue;
  move: Move | null;
  pieces: VisiblePiece[];
  revealed?: boolean;
  captured?: boolean;
  actorSide?: SideValue;
}

export interface StepAnalysis {
  from: Position;
  to: Position;
  winrateEstimate: number;
}

export interface SavedReplay {
  id: string;
  uid: number;
  opponentName: string;
  isPvE: boolean;
  aiDifficulty?: AiDifficultyValue;
  mySide: SideValue;
  winner: SideValue;
  reason: number;
  totalMoves: number;
  finishedAtMs: number;
  frames: ReplayFrame[];
  analysis: Record<number, StepAnalysis>;
}

const CUSTOM_AVATAR_DATA_URL_RE = /^data:image\/(png|jpeg|webp);base64,[A-Za-z0-9+/=]+$/;

export function getCustomAvatarUrl(avatarId?: string): string | null {
  if (!avatarId) return null;
  const trimmed = avatarId.trim();
  if (!CUSTOM_AVATAR_DATA_URL_RE.test(trimmed)) return null;
  return trimmed;
}

const STORAGE_REPLAYS_KEY = 'xiangqi_saved_replays_v1';
const MAX_SAVED_REPLAYS_PER_USER = 10;

type ReplayStoreMap = Record<string, SavedReplay[]>;

function readStoreMap(): ReplayStoreMap {
  try {
    const raw = localStorage.getItem(STORAGE_REPLAYS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (parsed && typeof parsed === 'object') {
      return parsed as ReplayStoreMap;
    }
  } catch {
    // Ignore corrupted storage.
  }
  return {};
}

function writeStoreMap(map: ReplayStoreMap): void {
  try {
    localStorage.setItem(STORAGE_REPLAYS_KEY, JSON.stringify(map));
  } catch {
    // Ignore storage quota errors.
  }
}

export function loadUserReplays(uid: number): SavedReplay[] {
  if (uid <= 0) return [];
  const map = readStoreMap();
  const list = map[String(uid)];
  return Array.isArray(list) ? list : [];
}

export function saveUserReplay(replay: SavedReplay): SavedReplay[] {
  if (replay.uid <= 0 || replay.frames.length === 0) {
    return loadUserReplays(replay.uid);
  }
  const map = readStoreMap();
  const key = String(replay.uid);
  const existing = Array.isArray(map[key]) ? map[key] : [];
  const filtered = existing.filter((r) => r.id !== replay.id);
  const next = [replay, ...filtered].slice(0, MAX_SAVED_REPLAYS_PER_USER);
  map[key] = next;
  writeStoreMap(map);
  return next;
}

export function deleteUserReplay(uid: number, replayId: string): SavedReplay[] {
  if (uid <= 0) return [];
  const map = readStoreMap();
  const key = String(uid);
  const existing = Array.isArray(map[key]) ? map[key] : [];
  const next = existing.filter((r) => r.id !== replayId);
  map[key] = next;
  writeStoreMap(map);
  return next;
}

export function updateReplayStepAnalysis(
  uid: number,
  replayId: string,
  stepIndex: number,
  analysis: StepAnalysis,
): SavedReplay[] {
  if (uid <= 0) return [];
  const map = readStoreMap();
  const key = String(uid);
  const existing = Array.isArray(map[key]) ? map[key] : [];
  const next = existing.map((r) => {
    if (r.id !== replayId) return r;
    return {
      ...r,
      analysis: {
        ...(r.analysis || {}),
        [stepIndex]: analysis,
      },
    };
  });
  map[key] = next;
  writeStoreMap(map);
  return next;
}

export function formatMoveCoord(move: Move | null | undefined): string {
  if (!move) return '—';
  const colChar = (c: number): string => String.fromCharCode(65 + c);
  return `${colChar(move.from.col)}${9 - move.from.row} → ${colChar(move.to.col)}${9 - move.to.row}`;
}
