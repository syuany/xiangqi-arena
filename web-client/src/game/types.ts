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
  UPDATE_PROFILE_REQ: 107,
  UPDATE_PROFILE_RESP: 108,
  MATCH_START_REQ: 201,
  MATCH_START_RESP: 202,
  MATCH_CANCEL_REQ: 203,
  MATCH_CANCEL_RESP: 204,
  MATCH_FOUND_NOTIFY: 205,
  CHAT_SEND_REQ: 210,
  CHAT_BROADCAST: 211,
  CHAT_HISTORY_NOTIFY: 212,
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
  UNDO_REQ: 310,
  HINT_REQ: 311,
  HINT_RESP: 312,
  DRAW_OFFER_REQ: 313,
  DRAW_OFFER_RESP: 314,
  ANALYZE_REQ: 315,
  ANALYZE_RESP: 316,
  LEAVE_ROOM_REQ: 317,
  LEAVE_ROOM_RESP: 318,
  USE_ITEM_REQ: 319,
  USE_ITEM_RESP: 320,
  ANALYZE_CANCEL_REQ: 321,
  ROOM_READY_REQ: 322,
  ROOM_CONFIG_REQ: 323,
  ROOM_LOBBY_NOTIFY: 324,
  PEER_PRESENCE_NOTIFY: 325,
  DRAW_OFFER_NOTIFY: 326,
  DRAW_REPLY_REQ: 327,
  UNDO_OFFER_NOTIFY: 328,
  UNDO_REPLY_REQ: 329,
  UNDO_RESP: 330,
  SHOP_LIST_REQ: 401,
  SHOP_LIST_RESP: 402,
  SHOP_BUY_REQ: 403,
  SHOP_BUY_RESP: 404,
  SKIN_EQUIP_REQ: 405,
  SKIN_EQUIP_RESP: 406,
} as const;

/** Unified gateway error codes aligned with `proto/common/types.proto`. */
export const ErrorCode = {
  OK: 0,
  INTERNAL: 1000,
  INVALID_PARAM: 1001,
  UNAUTHORIZED: 1002,
  DUPLICATE_LOGIN: 1003,
  RATE_LIMITED: 1004,
  ALREADY_IN_MATCH: 2001,
  ALREADY_IN_ROOM: 2002,
  ROOM_NOT_FOUND: 2003,
  NOT_YOUR_TURN: 2004,
  ILLEGAL_MOVE: 2005,
  GAME_ALREADY_OVER: 2006,
  INSUFFICIENT_POINTS: 3001,
  SKIN_NOT_FOUND: 3002,
  SKIN_ALREADY_OWNED: 3003,
  DUPLICATE_ORDER: 3004,
} as const;

/** Matchmaking mode identifiers aligned with `proto/client/lobby.proto`. */
export const MatchType = {
  RANKED_PVP: 1,
  PVE_AI: 2,
} as const;

export type MatchTypeValue = (typeof MatchType)[keyof typeof MatchType];

/** C++ Jieqi AI difficulty tiers aligned with `proto/client/lobby.proto`. */
export const AiDifficulty = {
  EASY: 1,
  MEDIUM: 2,
  MASTER: 3,
} as const;

export type AiDifficultyValue = (typeof AiDifficulty)[keyof typeof AiDifficulty];

/** Cosmetic skin and item categories aligned with `proto/client/shop.proto`. */
export const SkinCategory = {
  UNSPECIFIED: 0,
  BOARD: 1,
  PIECE: 2,
  AVATAR_FRAME: 3,
  ITEM: 4,
} as const;

export type SkinCategoryValue = (typeof SkinCategory)[keyof typeof SkinCategory];

/** Default equipped cosmetic skin and item identifiers. */
export const DEFAULT_BOARD_SKIN_ID = 1;
export const DEFAULT_PIECE_SKIN_ID = 101;
export const RENAME_CARD_SKIN_ID = 3001;
export const DEFAULT_INITIAL_POINTS = 1000;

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

/** Equipped cosmetic skin identifiers for a player. */
export interface SkinLoadout {
  board_skin_id: number;
  piece_skin_id: number;
  avatar_frame_id?: number;
}

/** Per-player clock, presence status, and equipped skins in a room snapshot. */
export interface PlayerView {
  uid: number;
  nickname: string;
  avatar_id?: string;
  online: boolean;
  total_left_ms: number;
  step_left_ms: number;
  skins?: SkinLoadout;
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
  red_captured_hidden?: boolean[];
  black_captured: PieceTypeValue[];
  black_captured_hidden?: boolean[];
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
  captured_was_hidden?: boolean;
  is_check: boolean;
  snapshot: RoomSnapshot;
}

/** Per-difficulty PvE wins/losses/draws record. */
export interface DifficultyRecord {
  wins: number;
  losses: number;
  draws: number;
}

/** Player PvE match stats broken down by AI difficulty tier. */
export interface PvEStats {
  easy: DifficultyRecord;
  medium: DifficultyRecord;
  master: DifficultyRecord;
}

/** Game-over notification including idempotent ELO and points settlement deltas. */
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
  red_points_reward?: number;
  black_points_reward?: number;
  red_points?: number;
  black_points?: number;
  red_pve_stats?: PvEStats;
  black_pve_stats?: PvEStats;
  red_pvp_stats?: DifficultyRecord;
  black_pvp_stats?: DifficultyRecord;
  undo_penalty?: boolean;
}

/** Login, guest login, or in-place guest-to-registered upgrade request payload. */
export interface LoginReq {
  token?: string;
  uid?: number;
  nickname?: string;
  is_guest?: boolean;
  upgrade_guest?: boolean;
}

/** Login response payload carrying identity, username, guest flag, JWT token, ELO, points, skins, and active room. */
export interface LoginResp {
  uid: number;
  username?: string;
  nickname: string;
  is_guest?: boolean;
  avatar_id?: string;
  remaining_renames?: number;
  token: string;
  elo: number;
  rank_title: string;
  wins: number;
  losses: number;
  draws?: number;
  pve_stats?: PvEStats;
  pvp_stats?: DifficultyRecord;
  points?: number;
  skins?: SkinLoadout;
  room_id?: string;
}

/** Response confirming updated nickname/avatar, remaining rename quota, or gift redemption. */
export interface UpdateProfileResp {
  uid: number;
  nickname: string;
  avatar_id?: string;
  remaining_renames: number;
  gift_redeemed?: boolean;
  gift_delta?: number;
  points?: number;
}

/** Single shop catalog skin or utility item with ownership and equip status. */
export interface SkinItem {
  skin_id: number;
  name: string;
  category: SkinCategoryValue;
  price_points: number;
  asset_key: string;
  owned: boolean;
  equipped: boolean;
  consumable?: boolean;
  owned_count?: number;
  description?: string;
}

/** Response payload confirming consumption of a backpack utility item. */
export interface UseItemResp {
  item_id: number;
  remaining_count: number;
  remaining_renames: number;
}

/** Response payload for shop skin list query. */
export interface ShopListResp {
  current_points: number;
  items: SkinItem[];
}

/** Response payload for idempotent skin purchase. */
export interface ShopBuyResp {
  order_no: string;
  remaining_points: number;
  skin_id: number;
  idempotent_hit?: boolean;
}

/** Response payload confirming a newly equipped skin. */
export interface SkinEquipResp {
  skin_id: number;
  category: SkinCategoryValue;
  skins: SkinLoadout;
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

/** Synced recent room chat history sent on reconnect / rejoin. */
export interface ChatHistoryNotify {
  room_id: string;
  messages: ChatBroadcast[];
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

/** AI hint move recommendation response. */
export interface HintResp {
  room_id: string;
  move_count?: number;
  from: Position;
  to: Position;
  winrate_estimate: number;
}

/** Draw offer status or AI/opponent evaluation response. */
export interface DrawOfferResp {
  room_id: string;
  accepted: boolean;
  pending?: boolean;
  message?: string;
  remaining_count?: number;
}

/** Real-time PVP draw offer notification pushed to the opponent. */
export interface DrawOfferNotify {
  room_id: string;
  from_uid?: number;
  from_nickname?: string;
  active: boolean;
}

/** Real-time PVP undo request notification pushed to the opponent. */
export interface UndoOfferNotify {
  room_id: string;
  from_uid?: number;
  from_nickname?: string;
  steps?: number;
  active: boolean;
  timeout_sec?: number;
  expires_at_ms?: number;
}

/** PVP undo request status or opponent reply response. */
export interface UndoResp {
  room_id: string;
  accepted: boolean;
  pending?: boolean;
  message?: string;
  timeout_sec?: number;
  expires_at_ms?: number;
  remaining_count?: number;
}

/** Read-only replay position AI analysis response. */
export interface AnalyzeResp {
  request_id?: string;
  from: Position;
  to: Position;
  winrate_estimate: number;
}

/** Response confirming the player has left the room. */
export interface LeaveRoomResp {
  room_id?: string;
  left: boolean;
}

/** Synced PVP room pre-game / post-game ready & time-control state. */
export interface RoomLobbyNotify {
  room_id: string;
  host_uid: number;
  red_uid: number;
  red_nickname?: string;
  red_avatar?: string;
  red_ready: boolean;
  black_uid: number;
  black_nickname?: string;
  black_avatar?: string;
  black_ready: boolean;
  total_timeout_ms: number;
  step_timeout_ms: number;
  phase: 'pregame' | 'playing' | 'postgame' | 'closed';
  round_num: number;
  config_changed?: boolean;
  notice?: string;
}

/** Real-time opponent online/offline presence push for an active room. */
export interface PeerPresenceNotify {
  room_id: string;
  uid: number;
  online: boolean;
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
