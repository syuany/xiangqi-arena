/**
 * Shared client/gateway protocol constants and wire DTOs.
 *
 * Wire DTO properties intentionally keep snake_case to match the Protobuf and
 * Go JSON payload schema (permitted by Google TypeScript Style Guide for
 * external serialization formats).
 */

/** WebSocket command IDs aligned with `proto/client/envelope.proto`. */
export const CmdId = {
  LOGIN_REQ: 101,
  LOGIN_RESP: 102,
  HEARTBEAT_REQ: 103,
  HEARTBEAT_RESP: 104,
  KICK_OUT_NOTIFY: 105,
  MATCH_START_REQ: 201,
  MATCH_START_RESP: 202,
  MATCH_CANCEL_REQ: 203,
  MATCH_CANCEL_RESP: 204,
  MATCH_FOUND_NOTIFY: 205,
  CHAT_SEND_REQ: 210,
  CHAT_BROADCAST: 211,
  LEADERBOARD_REQ: 220,
  LEADERBOARD_RESP: 221,
  ROOM_CREATE_REQ: 300,
  ROOM_JOIN_REQ: 301,
  ROOM_SNAPSHOT_NOTIFY: 302,
  MOVE_REQ: 303,
  MOVE_BROADCAST: 304,
  RESIGN_REQ: 305,
  GAME_OVER_NOTIFY: 308,
  ROOM_SNAPSHOT_REQ: 309,
} as const;

/** Unified gateway error codes aligned with `proto/common/types.proto`. */
export const ErrorCode = {
  OK: 0,
  INTERNAL: 1000,
  INVALID_PARAM: 1001,
  UNAUTHORIZED: 1002,
  DUPLICATE_LOGIN: 1003,
  ALREADY_IN_MATCH: 2001,
  ALREADY_IN_ROOM: 2002,
  ROOM_NOT_FOUND: 2003,
  NOT_YOUR_TURN: 2004,
  ILLEGAL_MOVE: 2005,
  GAME_ALREADY_OVER: 2006,
} as const;

/** Supported chess game modes. */
export const GameMode = {
  JIEQI: 1,
  XIANGQI: 2,
  BANQI: 3,
} as const;

/** Chat channel identifiers aligned with `proto/client/lobby.proto`. */
export const ChatChannel = {
  WORLD: 1,
  ROOM: 2,
} as const;

export type ChatChannelValue = (typeof ChatChannel)[keyof typeof ChatChannel];

/** Player side values. */
export const Side = {
  NONE: 0,
  RED: 1,
  BLACK: 2,
} as const;

export type SideValue = (typeof Side)[keyof typeof Side];

/** Piece type identifiers (unrevealed Jieqi pieces always arrive as HIDDEN). */
export const PieceType = {
  NONE: 0,
  HIDDEN: 1,
  GENERAL: 2,
  ADVISOR: 3,
  ELEPHANT: 4,
  HORSE: 5,
  CHARIOT: 6,
  CANNON: 7,
  SOLDIER: 8,
} as const;

export type PieceTypeValue = (typeof PieceType)[keyof typeof PieceType];

/** Authoritative room lifecycle states. */
export const RoomState = {
  WAITING: 0,
  PLAYING: 1,
  FINISHED: 2,
} as const;

export type RoomStateValue = (typeof RoomState)[keyof typeof RoomState];

/** Reasons a match ended. */
export const GameOverReason = {
  NONE: 0,
  CHECKMATE: 1,
  RESIGN: 2,
  STEP_TIMEOUT: 3,
  TOTAL_TIMEOUT: 4,
  DISCONNECT_TIMEOUT: 5,
  DRAW_AGREED: 6,
  STALEMATE: 7,
} as const;

/** Board coordinate on the 10x9 xiangqi grid. */
export interface Position {
  row: number;
  col: number;
}

/** Single piece move from source to target position. */
export interface Move {
  from: Position;
  to: Position;
}

/** Sanitized piece view delivered by the authoritative C++ engine. */
export interface VisiblePiece {
  piece_id: number;
  side: SideValue;
  type: PieceTypeValue;
  is_hidden: boolean;
  row: number;
  col: number;
}

/** Per-player clock and presence status in a room snapshot. */
export interface PlayerView {
  uid: number;
  nickname: string;
  online: boolean;
  total_left_ms: number;
  step_left_ms: number;
}

/** Full sanitized room state snapshot. */
export interface RoomSnapshot {
  room_id: string;
  match_id: string;
  state: RoomStateValue;
  mode: number;
  seq_version: number;
  current_turn: SideValue;
  move_count: number;
  winner: SideValue;
  game_over_reason: number;
  red_player: PlayerView;
  black_player: PlayerView;
  pieces: VisiblePiece[];
  red_captured: PieceTypeValue[];
  black_captured: PieceTypeValue[];
}

/** Move broadcast sent to both room participants after C++ validation. */
export interface MoveBroadcast {
  room_id: string;
  actor_uid: number;
  move: Move;
  revealed: boolean;
  revealed_piece: PieceTypeValue;
  captured: boolean;
  captured_piece: PieceTypeValue;
  is_check: boolean;
  snapshot: RoomSnapshot;
}

/** Game-over notification including idempotent ELO settlement deltas. */
export interface GameOverNotify {
  room_id: string;
  match_id: string;
  red_uid: number;
  black_uid: number;
  winner: SideValue;
  reason: number;
  red_elo_delta?: number;
  black_elo_delta?: number;
  red_elo?: number;
  black_elo?: number;
}

/** Login response payload carrying identity, JWT token, ELO stats, and active room. */
export interface LoginResp {
  uid: number;
  nickname: string;
  token: string;
  elo: number;
  rank_title: string;
  wins: number;
  losses: number;
  room_id?: string;
}

/** Response confirming matchmaking queue enrollment. */
export interface MatchStartResp {
  estimated_wait_sec: number;
  queue_size: number;
}

/** Response confirming matchmaking queue cancellation. */
export interface MatchCancelResp {
  cancelled: boolean;
}

/** Public opponent summary carried in a match-found push. */
export interface MatchOpponent {
  uid: number;
  nickname: string;
  elo: number;
  rank_title: string;
  is_bot: boolean;
}

/** Push notification sent when matchmaking pairs two opponents. */
export interface MatchFoundNotify {
  room_id: string;
  match_id: string;
  mode: number;
  your_side: SideValue;
  opponent: MatchOpponent;
}

/** Broadcast chat message for world or room channel. */
export interface ChatBroadcast {
  channel: ChatChannelValue;
  room_id?: string;
  sender_uid: number;
  sender_nickname: string;
  content: string;
  sent_at_ms: number;
}

/** Single row in the ELO leaderboard response. */
export interface LeaderboardEntry {
  rank: number;
  uid: number;
  nickname: string;
  elo: number;
  rank_title: string;
  wins: number;
  losses: number;
}

/** Leaderboard response containing Top-N entries and caller's own rank. */
export interface LeaderboardResp {
  entries: LeaderboardEntry[];
  self_rank: number;
}

/** Unified WebSocket JSON envelope. */
export interface WsEnvelope<T = unknown> {
  cmd: number;
  seq?: number;
  timestamp_ms?: number;
  code: number;
  message?: string;
  payload?: T;
}

/** Formats a piece label for board/captured-pool rendering. */
export function pieceLabel(side: SideValue, type: PieceTypeValue, isHidden = false): string {
  if (isHidden || type === PieceType.HIDDEN) {
    return '暗';
  }
  if (side === Side.RED) {
    switch (type) {
      case PieceType.GENERAL:
        return '帅';
      case PieceType.ADVISOR:
        return '仕';
      case PieceType.ELEPHANT:
        return '相';
      case PieceType.HORSE:
        return '马';
      case PieceType.CHARIOT:
        return '车';
      case PieceType.CANNON:
        return '炮';
      case PieceType.SOLDIER:
        return '兵';
      default:
        return '?';
    }
  }
  switch (type) {
    case PieceType.GENERAL:
      return '将';
    case PieceType.ADVISOR:
      return '士';
    case PieceType.ELEPHANT:
      return '象';
    case PieceType.HORSE:
      return '马';
    case PieceType.CHARIOT:
      return '车';
    case PieceType.CANNON:
      return '炮';
    case PieceType.SOLDIER:
      return '卒';
    default:
      return '?';
  }
}

/** Formats a game-over reason code into a user-facing Chinese label. */
export function gameOverReasonLabel(reason: number): string {
  switch (reason) {
    case GameOverReason.CHECKMATE:
      return '将死';
    case GameOverReason.RESIGN:
      return '认输';
    case GameOverReason.STEP_TIMEOUT:
      return '步时超时判负';
    case GameOverReason.TOTAL_TIMEOUT:
      return '总局时耗尽判负';
    case GameOverReason.DISCONNECT_TIMEOUT:
      return '掉线超时判负';
    case GameOverReason.DRAW_AGREED:
      return '协议和棋';
    case GameOverReason.STALEMATE:
      return '困毙';
    default:
      return '对局结束';
  }
}
