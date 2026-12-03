import {
  AiDifficulty,
  type AiDifficultyValue,
  GameOverReason,
  type Move,
  PieceType,
  type PieceTypeValue,
  type Position,
  Side,
  type SideValue,
  type VisiblePiece,
} from './types';

/** Single board state frame stored in a local replay timeline. */
export interface ReplayFrame {
  moveNumber: number;
  turn: SideValue;
  move: Move | null;
  pieces: VisiblePiece[];
  revealed?: boolean;
  captured?: boolean;
  actorSide?: SideValue;
}

/** AI move recommendation and winrate estimate for one replay ply. */
export interface StepAnalysis {
  from: Position;
  to: Position;
  winrateEstimate: number;
}

/** Complete replay record persisted per user in localStorage. */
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
  redPieceSkinId?: number;
  blackPieceSkinId?: number;
  redAvatar?: string;
  blackAvatar?: string;
}

/** Result union returned when parsing an uploaded replay JSON file. */
export type ReplayImportResult =
  | { ok: true; replay: SavedReplay }
  | { ok: false; error: string };

/** Maximum allowed size (bytes) for an uploaded replay JSON file. */
export const MAX_REPLAY_IMPORT_BYTES = 2 * 1024 * 1024;

const BOARD_ROWS = 10;
const BOARD_COLS = 9;
const MAX_PIECES_PER_FRAME = BOARD_ROWS * BOARD_COLS;
const MAX_IMPORT_FRAMES = 2_000;
const MAX_IMPORT_ID_LENGTH = 64;
const MAX_IMPORT_NAME_LENGTH = 64;
const ASCII_CODE_A = 65;
const MAX_ROW_INDEX = BOARD_ROWS - 1;
const MIN_FEN_DIGIT = '1';
const MAX_FEN_DIGIT = '9';
const RADIX_DECIMAL = 10;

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

/** Formats a move coordinate pair into human-readable algebraic notation. */
export function formatMoveCoord(move: Move | null | undefined): string {
  if (!move) return '—';
  const colChar = (c: number): string => String.fromCharCode(ASCII_CODE_A + c);
  return `${colChar(move.from.col)}${MAX_ROW_INDEX - move.from.row} → ${colChar(move.to.col)}${MAX_ROW_INDEX - move.to.row}`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isValidCoord(row: unknown, col: unknown): boolean {
  return (
    typeof row === 'number' &&
    typeof col === 'number' &&
    Number.isInteger(row) &&
    Number.isInteger(col) &&
    row >= 0 &&
    row < BOARD_ROWS &&
    col >= 0 &&
    col < BOARD_COLS
  );
}

function parsePosition(raw: unknown): Position | null {
  if (!isRecord(raw)) return null;
  if (!isValidCoord(raw.row, raw.col)) return null;
  return { row: raw.row as number, col: raw.col as number };
}

function parseMove(raw: unknown): Move | null {
  if (!isRecord(raw)) return null;
  const from = parsePosition(raw.from);
  const to = parsePosition(raw.to);
  if (!from || !to) return null;
  return { from, to };
}

function parseSideValue(raw: unknown): SideValue | null {
  if (raw === Side.NONE || raw === Side.RED || raw === Side.BLACK) {
    return raw;
  }
  if (typeof raw === 'string') {
    const lower = raw.trim().toLowerCase();
    if (lower === 'red' || lower === 'w') return Side.RED;
    if (lower === 'black' || lower === 'b') return Side.BLACK;
    if (lower === 'draw' || lower === 'none' || lower === '') return Side.NONE;
  }
  return null;
}

function parsePieceTypeValue(raw: unknown): PieceTypeValue | null {
  if (
    typeof raw === 'number' &&
    Number.isInteger(raw) &&
    raw >= PieceType.NONE &&
    raw <= PieceType.SOLDIER
  ) {
    return raw as PieceTypeValue;
  }
  if (typeof raw === 'string') {
    switch (raw.trim().toLowerCase()) {
      case 'hidden':
        return PieceType.HIDDEN;
      case 'general':
      case 'king':
        return PieceType.GENERAL;
      case 'advisor':
        return PieceType.ADVISOR;
      case 'elephant':
      case 'bishop':
        return PieceType.ELEPHANT;
      case 'horse':
      case 'knight':
        return PieceType.HORSE;
      case 'chariot':
      case 'rook':
        return PieceType.CHARIOT;
      case 'cannon':
        return PieceType.CANNON;
      case 'soldier':
      case 'pawn':
        return PieceType.SOLDIER;
      default:
        return null;
    }
  }
  return null;
}

function parseAiDifficultyValue(raw: unknown): AiDifficultyValue | undefined {
  if (
    raw === AiDifficulty.EASY ||
    raw === AiDifficulty.MEDIUM ||
    raw === AiDifficulty.MASTER
  ) {
    return raw;
  }
  return undefined;
}

function parseEndReason(raw: unknown): number {
  if (typeof raw === 'number' && Number.isInteger(raw) && raw >= 0) {
    return raw;
  }
  if (typeof raw === 'string') {
    switch (raw.trim().toLowerCase()) {
      case 'checkmate':
        return GameOverReason.CHECKMATE;
      case 'resign':
        return GameOverReason.RESIGN;
      case 'step_timeout':
        return GameOverReason.STEP_TIMEOUT;
      case 'total_timeout':
        return GameOverReason.TOTAL_TIMEOUT;
      case 'disconnect_timeout':
        return GameOverReason.DISCONNECT_TIMEOUT;
      case 'draw_agreed':
        return GameOverReason.DRAW_AGREED;
      case 'stalemate':
        return GameOverReason.STALEMATE;
      default:
        return GameOverReason.NONE;
    }
  }
  return GameOverReason.NONE;
}

function fenCharToPiece(
  ch: string,
): { side: SideValue; type: PieceTypeValue; isHidden: boolean } | null {
  const isRed = ch >= 'A' && ch <= 'Z';
  const side: SideValue = isRed ? Side.RED : Side.BLACK;
  switch (ch.toLowerCase()) {
    case 'k':
      return { side, type: PieceType.GENERAL, isHidden: false };
    case 'a':
      return { side, type: PieceType.ADVISOR, isHidden: false };
    case 'b':
    case 'e':
      return { side, type: PieceType.ELEPHANT, isHidden: false };
    case 'n':
    case 'h':
      return { side, type: PieceType.HORSE, isHidden: false };
    case 'r':
      return { side, type: PieceType.CHARIOT, isHidden: false };
    case 'c':
      return { side, type: PieceType.CANNON, isHidden: false };
    case 'p':
      return { side, type: PieceType.SOLDIER, isHidden: false };
    case 'x':
      return { side, type: PieceType.HIDDEN, isHidden: true };
    default:
      return null;
  }
}

interface ParsedFen {
  pieces: VisiblePiece[];
  turn: SideValue;
}

function parseFenString(fen: string): ParsedFen | null {
  const trimmed = fen.trim();
  if (!trimmed) return null;
  const parts = trimmed.split(/\s+/);
  const boardPart = parts[0];
  if (!boardPart) return null;

  const ranks = boardPart.split('/');
  if (ranks.length !== BOARD_ROWS) return null;

  const pieces: VisiblePiece[] = [];
  let nextPieceId = 1;
  for (let row = 0; row < BOARD_ROWS; row++) {
    const rankStr = ranks[row];
    if (!rankStr) return null;
    let col = 0;
    for (let i = 0; i < rankStr.length; i++) {
      const ch = rankStr[i];
      if (!ch) return null;
      if (ch >= MIN_FEN_DIGIT && ch <= MAX_FEN_DIGIT) {
        col += Number.parseInt(ch, RADIX_DECIMAL);
      } else {
        const info = fenCharToPiece(ch);
        if (!info || col >= BOARD_COLS) return null;
        pieces.push({
          piece_id: nextPieceId++,
          side: info.side,
          type: info.type,
          is_hidden: info.isHidden,
          row,
          col,
        });
        col += 1;
      }
    }
    if (col !== BOARD_COLS) return null;
  }

  const turnToken = parts[1]?.toLowerCase();
  const turn: SideValue = turnToken === 'b' ? Side.BLACK : Side.RED;
  return { pieces, turn };
}

function alignPieceIds(
  prevPieces: VisiblePiece[],
  nextPieces: VisiblePiece[],
  move: Move,
): VisiblePiece[] {
  const prevBySquare = new Map<string, VisiblePiece>();
  let maxId = 0;
  for (const p of prevPieces) {
    prevBySquare.set(`${p.row},${p.col}`, p);
    if (p.piece_id > maxId) maxId = p.piece_id;
  }
  const movedFrom = prevBySquare.get(`${move.from.row},${move.from.col}`);
  return nextPieces.map((p) => {
    if (p.row === move.to.row && p.col === move.to.col && movedFrom) {
      return { ...p, piece_id: movedFrom.piece_id };
    }
    const existing = prevBySquare.get(`${p.row},${p.col}`);
    if (existing && existing.side === p.side) {
      return { ...p, piece_id: existing.piece_id };
    }
    maxId += 1;
    return { ...p, piece_id: maxId };
  });
}

function parseServerGameRecord(
  obj: Record<string, unknown>,
  currentUid: number,
  fileName?: string,
): ReplayImportResult {
  const initialFen =
    typeof obj.initial_fen === 'string' ? obj.initial_fen : '';
  const initialParsed = parseFenString(initialFen);
  if (!initialParsed) {
    return { ok: false, error: '棋谱文件缺少有效的初始局面（initial_fen）' };
  }

  const rawMoves = Array.isArray(obj.moves) ? obj.moves : [];
  if (rawMoves.length > MAX_IMPORT_FRAMES) {
    return { ok: false, error: '棋谱步数超出允许上限' };
  }

  const frames: ReplayFrame[] = [
    {
      moveNumber: 0,
      turn: initialParsed.turn,
      move: null,
      pieces: initialParsed.pieces,
    },
  ];

  let prevPieces = initialParsed.pieces;
  let prevTurn = initialParsed.turn;

  for (let i = 0; i < rawMoves.length; i++) {
    const rawEntry = rawMoves[i];
    if (!isRecord(rawEntry)) {
      return { ok: false, error: `第 ${i + 1} 步走法格式无效` };
    }
    const move = parseMove(rawEntry);
    if (!move) {
      return { ok: false, error: `第 ${i + 1} 步棋盘坐标无效` };
    }
    const actorSide = parseSideValue(rawEntry.side) ?? prevTurn;
    const revealed = Boolean(rawEntry.revealed);
    const captured = Boolean(rawEntry.captured);

    let nextPieces: VisiblePiece[];
    let nextTurn: SideValue = actorSide === Side.RED ? Side.BLACK : Side.RED;

    if (typeof rawEntry.fen_after === 'string' && rawEntry.fen_after.trim()) {
      const parsedAfter = parseFenString(rawEntry.fen_after);
      if (!parsedAfter) {
        return { ok: false, error: `第 ${i + 1} 步局面 FEN 无效` };
      }
      nextPieces = alignPieceIds(prevPieces, parsedAfter.pieces, move);
      nextTurn = parsedAfter.turn;
    } else {
      const moving = prevPieces.find(
        (p) => p.row === move.from.row && p.col === move.from.col,
      );
      if (!moving) {
        return { ok: false, error: `第 ${i + 1} 步起点无棋子` };
      }
      const revealedType = parsePieceTypeValue(rawEntry.revealed_piece);
      const filtered = prevPieces.filter(
        (p) =>
          !(p.row === move.from.row && p.col === move.from.col) &&
          !(p.row === move.to.row && p.col === move.to.col),
      );
      filtered.push({
        ...moving,
        row: move.to.row,
        col: move.to.col,
        is_hidden: revealed ? false : moving.is_hidden,
        type:
          revealed && revealedType !== null && revealedType !== PieceType.NONE
            ? revealedType
            : moving.type,
      });
      nextPieces = filtered;
    }

    frames.push({
      moveNumber: i + 1,
      turn: nextTurn,
      move,
      pieces: nextPieces,
      revealed,
      captured,
      actorSide,
    });
    prevPieces = nextPieces;
    prevTurn = nextTurn;
  }

  const redPlayer = isRecord(obj.red_player) ? obj.red_player : {};
  const blackPlayer = isRecord(obj.black_player) ? obj.black_player : {};
  const redUid = typeof redPlayer.uid === 'number' ? redPlayer.uid : 0;
  const blackUid = typeof blackPlayer.uid === 'number' ? blackPlayer.uid : 0;
  const redIsBot = Boolean(redPlayer.is_bot) || redUid < 0;
  const blackIsBot = Boolean(blackPlayer.is_bot) || blackUid < 0;
  const redName =
    typeof redPlayer.nickname === 'string' && redPlayer.nickname.trim()
      ? redPlayer.nickname.trim()
      : '红方';
  const blackName =
    typeof blackPlayer.nickname === 'string' && blackPlayer.nickname.trim()
      ? blackPlayer.nickname.trim()
      : '黑方';
  const redAvatar =
    typeof redPlayer.avatar_id === 'string'
      ? (getCustomAvatarUrl(redPlayer.avatar_id) ?? undefined)
      : undefined;
  const blackAvatar =
    typeof blackPlayer.avatar_id === 'string'
      ? (getCustomAvatarUrl(blackPlayer.avatar_id) ?? undefined)
      : undefined;

  let mySide: SideValue = Side.RED;
  if (currentUid > 0 && blackUid === currentUid && redUid !== currentUid) {
    mySide = Side.BLACK;
  } else if (redIsBot && !blackIsBot) {
    mySide = Side.BLACK;
  }

  const opponentName = (mySide === Side.RED ? blackName : redName).slice(
    0,
    MAX_IMPORT_NAME_LENGTH,
  );
  const isPvE = Boolean(obj.is_pve) || redIsBot || blackIsBot;
  const rawMatchId =
    typeof obj.match_id === 'string' && obj.match_id.trim()
      ? obj.match_id.trim()
      : '';
  const fallbackName = fileName ? fileName.replace(/\.json$/i, '') : 'imported';
  const id = (rawMatchId || `import-${fallbackName}-${Date.now()}`).slice(
    0,
    MAX_IMPORT_ID_LENGTH,
  );
  const finishedAtMs =
    typeof obj.finished_at === 'number' && obj.finished_at > 0
      ? obj.finished_at
      : typeof obj.started_at === 'number' && obj.started_at > 0
        ? obj.started_at
        : Date.now();

  return {
    ok: true,
    replay: {
      id,
      uid: currentUid,
      opponentName,
      isPvE,
      aiDifficulty: isPvE
        ? parseAiDifficultyValue(obj.ai_difficulty)
        : undefined,
      mySide,
      winner: parseSideValue(obj.winner) ?? Side.NONE,
      reason: parseEndReason(obj.end_reason),
      totalMoves: rawMoves.length,
      finishedAtMs,
      frames,
      analysis: {},
      redAvatar,
      blackAvatar,
    },
  };
}

function parseSavedReplayRecord(
  obj: Record<string, unknown>,
  currentUid: number,
  fileName?: string,
): ReplayImportResult {
  const rawFrames = Array.isArray(obj.frames) ? obj.frames : [];
  if (rawFrames.length === 0) {
    return { ok: false, error: '棋谱文件不包含任何局面帧' };
  }
  if (rawFrames.length > MAX_IMPORT_FRAMES) {
    return { ok: false, error: '棋谱步数超出允许上限' };
  }

  const frames: ReplayFrame[] = [];
  for (let i = 0; i < rawFrames.length; i++) {
    const rf = rawFrames[i];
    if (!isRecord(rf) || !Array.isArray(rf.pieces)) {
      return { ok: false, error: `第 ${i} 帧数据格式无效` };
    }
    const turn = parseSideValue(rf.turn);
    if (turn === null || turn === Side.NONE) {
      return { ok: false, error: `第 ${i} 帧行棋方无效` };
    }
    const move = rf.move === null || rf.move === undefined ? null : parseMove(rf.move);
    if (rf.move !== null && rf.move !== undefined && !move) {
      return { ok: false, error: `第 ${i} 帧走法坐标无效` };
    }
    if (rf.pieces.length > MAX_PIECES_PER_FRAME) {
      return { ok: false, error: `第 ${i} 帧棋子数量超出棋盘上限` };
    }
    const pieces: VisiblePiece[] = [];
    for (let j = 0; j < rf.pieces.length; j++) {
      const rp = rf.pieces[j];
      if (!isRecord(rp)) {
        return { ok: false, error: `第 ${i} 帧棋子数据无效` };
      }
      if (!isValidCoord(rp.row, rp.col)) {
        return { ok: false, error: `第 ${i} 帧棋子坐标越界` };
      }
      const side = parseSideValue(rp.side);
      const pieceType = parsePieceTypeValue(rp.type);
      if (
        side === null ||
        side === Side.NONE ||
        pieceType === null ||
        pieceType === PieceType.NONE
      ) {
        return { ok: false, error: `第 ${i} 帧棋子属性无效` };
      }
      const pieceId =
        typeof rp.piece_id === 'number' && Number.isInteger(rp.piece_id)
          ? rp.piece_id
          : j + 1;
      pieces.push({
        piece_id: pieceId,
        side,
        type: pieceType,
        is_hidden: Boolean(rp.is_hidden) || pieceType === PieceType.HIDDEN,
        row: rp.row as number,
        col: rp.col as number,
      });
    }
    frames.push({
      moveNumber:
        typeof rf.moveNumber === 'number' && Number.isInteger(rf.moveNumber)
          ? rf.moveNumber
          : i,
      turn,
      move,
      pieces,
      revealed: typeof rf.revealed === 'boolean' ? rf.revealed : undefined,
      captured: typeof rf.captured === 'boolean' ? rf.captured : undefined,
      actorSide: parseSideValue(rf.actorSide) ?? undefined,
    });
  }

  const analysis: Record<number, StepAnalysis> = {};
  if (isRecord(obj.analysis)) {
    for (const [key, val] of Object.entries(obj.analysis)) {
      const idx = Number.parseInt(key, RADIX_DECIMAL);
      if (!Number.isInteger(idx) || idx < 0 || !isRecord(val)) continue;
      const from = parsePosition(val.from);
      const to = parsePosition(val.to);
      if (!from || !to || typeof val.winrateEstimate !== 'number') continue;
      analysis[idx] = {
        from,
        to,
        winrateEstimate: Math.max(0, Math.min(1, val.winrateEstimate)),
      };
    }
  }

  const fallbackName = fileName ? fileName.replace(/\.json$/i, '') : 'imported';
  const id = (
    typeof obj.id === 'string' && obj.id.trim()
      ? obj.id.trim()
      : `import-${fallbackName}-${Date.now()}`
  ).slice(0, MAX_IMPORT_ID_LENGTH);
  const opponentName = (
    typeof obj.opponentName === 'string' && obj.opponentName.trim()
      ? obj.opponentName.trim()
      : '导入棋谱'
  ).slice(0, MAX_IMPORT_NAME_LENGTH);
  const mySide = parseSideValue(obj.mySide);

  const redPieceSkinId =
    typeof obj.redPieceSkinId === 'number' &&
    Number.isInteger(obj.redPieceSkinId) &&
    obj.redPieceSkinId > 0
      ? obj.redPieceSkinId
      : undefined;
  const blackPieceSkinId =
    typeof obj.blackPieceSkinId === 'number' &&
    Number.isInteger(obj.blackPieceSkinId) &&
    obj.blackPieceSkinId > 0
      ? obj.blackPieceSkinId
      : undefined;
  const redAvatar =
    typeof obj.redAvatar === 'string'
      ? (getCustomAvatarUrl(obj.redAvatar) ?? undefined)
      : undefined;
  const blackAvatar =
    typeof obj.blackAvatar === 'string'
      ? (getCustomAvatarUrl(obj.blackAvatar) ?? undefined)
      : undefined;

  return {
    ok: true,
    replay: {
      id,
      uid: currentUid,
      opponentName,
      isPvE: Boolean(obj.isPvE),
      aiDifficulty: parseAiDifficultyValue(obj.aiDifficulty),
      mySide: mySide === Side.BLACK ? Side.BLACK : Side.RED,
      winner: parseSideValue(obj.winner) ?? Side.NONE,
      reason: parseEndReason(obj.reason),
      totalMoves:
        typeof obj.totalMoves === 'number' && Number.isInteger(obj.totalMoves)
          ? obj.totalMoves
          : Math.max(0, frames.length - 1),
      finishedAtMs:
        typeof obj.finishedAtMs === 'number' && obj.finishedAtMs > 0
          ? obj.finishedAtMs
          : Date.now(),
      frames,
      analysis,
      redPieceSkinId,
      blackPieceSkinId,
      redAvatar,
      blackAvatar,
    },
  };
}

/**
 * Parses and strictly validates an uploaded replay JSON string.
 * Supports both server `/api/replays/{id}?download=1` (`GameRecord`) files and
 * local `SavedReplay` frame-based JSON exports.
 */
export function parseImportedReplayJson(
  rawText: string,
  currentUid: number,
  fileName?: string,
): ReplayImportResult {
  if (!rawText.trim()) {
    return { ok: false, error: '棋谱文件为空' };
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(rawText);
  } catch {
    return { ok: false, error: '无法解析 JSON 文件，请检查文件格式' };
  }
  if (!isRecord(parsed)) {
    return { ok: false, error: '棋谱 JSON 根节点必须为对象' };
  }
  if (Array.isArray(parsed.frames)) {
    return parseSavedReplayRecord(parsed, currentUid, fileName);
  }
  if (typeof parsed.initial_fen === 'string' || Array.isArray(parsed.moves)) {
    return parseServerGameRecord(parsed, currentUid, fileName);
  }
  return {
    ok: false,
    error: '不支持的棋谱格式，请导入本平台保存的棋谱 JSON 文件',
  };
}
