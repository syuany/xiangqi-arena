/**
 * Shared client/gateway protocol constants and wire DTOs.
 *
 * Wire DTO properties intentionally keep snake_case to match the Protobuf and
 * Go JSON payload schema (permitted by Google TypeScript Style Guide for
 * external serialization formats).
 */
export const CmdId = {
  LOGIN_REQ: 101,
  LOGIN_RESP: 102,
  HEARTBEAT_REQ: 103,
  HEARTBEAT_RESP: 104,
  KICK_OUT_NOTIFY: 105,
  ROOM_CREATE_REQ: 300,
  ROOM_JOIN_REQ: 301,
  ROOM_SNAPSHOT_NOTIFY: 302,
  MOVE_REQ: 303,
  MOVE_BROADCAST: 304,
  RESIGN_REQ: 305,
  GAME_OVER_NOTIFY: 308,
  ROOM_SNAPSHOT_REQ: 309,
} as const;

export const Side = {
  NONE: 0,
  RED: 1,
  BLACK: 2,
} as const;

export type SideValue = (typeof Side)[keyof typeof Side];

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

export const RoomState = {
  WAITING: 0,
  PLAYING: 1,
  FINISHED: 2,
} as const;

export type RoomStateValue = (typeof RoomState)[keyof typeof RoomState];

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

export interface Position {
  row: number;
  col: number;
}

export interface Move {
  from: Position;
  to: Position;
}

export interface VisiblePiece {
  piece_id: number;
  side: SideValue;
  type: PieceTypeValue;
  is_hidden: boolean;
  row: number;
  col: number;
}

export interface PlayerView {
  uid: number;
  nickname: string;
  online: boolean;
  total_left_ms: number;
  step_left_ms: number;
}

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

export interface GameOverNotify {
  room_id: string;
  match_id: string;
  red_uid: number;
  black_uid: number;
  winner: SideValue;
  reason: number;
}

export interface LoginResp {
  uid: number;
  nickname: string;
  room_id?: string;
}

export interface WsEnvelope<T = unknown> {
  cmd: number;
  seq?: number;
  timestamp_ms?: number;
  code: number;
  message?: string;
  payload?: T;
}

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
