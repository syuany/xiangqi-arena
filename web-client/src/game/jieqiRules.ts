import {
  PieceType,
  type PieceTypeValue,
  type Position,
  Side,
  type SideValue,
  type VisiblePiece,
} from './types';

const BOARD_ROWS = 10;
const BOARD_COLS = 9;
const BOARD_CELL_COUNT = BOARD_ROWS * BOARD_COLS;
const MAX_ROW_INDEX = BOARD_ROWS - 1;
const PALACE_MIN_COL = 3;
const PALACE_MAX_COL = 5;
const RED_PALACE_MIN_ROW = 7;
const RED_PALACE_MAX_ROW = 9;
const BLACK_PALACE_MIN_ROW = 0;
const BLACK_PALACE_MAX_ROW = 2;
const RED_RIVER_ROW = 4;
const BLACK_RIVER_ROW = 5;

const ORTHOGONAL_DIRS: readonly (readonly [number, number])[] = [
  [-1, 0],
  [1, 0],
  [0, -1],
  [0, 1],
];

const DIAGONAL_STEP1_DIRS: readonly (readonly [number, number])[] = [
  [-1, -1],
  [-1, 1],
  [1, -1],
  [1, 1],
];

const DIAGONAL_STEP2_DIRS: readonly (readonly [number, number])[] = [
  [-2, -2],
  [-2, 2],
  [2, -2],
  [2, 2],
];

const HORSE_DIRS: readonly (readonly [number, number])[] = [
  [-2, -1],
  [-2, 1],
  [2, -1],
  [2, 1],
  [-1, -2],
  [-1, 2],
  [1, -2],
  [1, 2],
];

interface BoardCell {
  side: SideValue;
  type: PieceTypeValue;
  isHidden: boolean;
  slotType: PieceTypeValue;
}

type BoardGrid = (BoardCell | null)[];

function cellIndex(row: number, col: number): number {
  return row * BOARD_COLS + col;
}

function isValidPos(row: number, col: number): boolean {
  return row >= 0 && row < BOARD_ROWS && col >= 0 && col < BOARD_COLS;
}

function opponentOf(side: SideValue): SideValue {
  if (side === Side.RED) return Side.BLACK;
  if (side === Side.BLACK) return Side.RED;
  return Side.NONE;
}

function isInPalace(side: SideValue, row: number, col: number): boolean {
  if (col < PALACE_MIN_COL || col > PALACE_MAX_COL) {
    return false;
  }
  if (side === Side.RED) {
    return row >= RED_PALACE_MIN_ROW && row <= RED_PALACE_MAX_ROW;
  }
  if (side === Side.BLACK) {
    return row >= BLACK_PALACE_MIN_ROW && row <= BLACK_PALACE_MAX_ROW;
  }
  return false;
}

function hasCrossedRiver(side: SideValue, row: number): boolean {
  if (side === Side.RED) {
    return row <= RED_RIVER_ROW;
  }
  if (side === Side.BLACK) {
    return row >= BLACK_RIVER_ROW;
  }
  return false;
}

/**
 * Resolves the initial Xiangqi slot piece type for a hidden Jieqi piece based on
 * its starting coordinate (mirrors `kRedHiddenSlots` in `jieqi_logic.cc`).
 */
export function getInitialSlotType(
  side: SideValue,
  row: number,
  col: number,
): PieceTypeValue {
  const canonicalRedRow = side === Side.BLACK ? MAX_ROW_INDEX - row : row;
  if (canonicalRedRow === 9) {
    if (col === 0 || col === 8) return PieceType.CHARIOT;
    if (col === 1 || col === 7) return PieceType.HORSE;
    if (col === 2 || col === 6) return PieceType.ELEPHANT;
    if (col === 3 || col === 5) return PieceType.ADVISOR;
    if (col === 4) return PieceType.GENERAL;
  } else if (canonicalRedRow === 7) {
    if (col === 1 || col === 7) return PieceType.CANNON;
  } else if (canonicalRedRow === 6) {
    if (col === 0 || col === 2 || col === 4 || col === 6 || col === 8) {
      return PieceType.SOLDIER;
    }
  }
  return PieceType.NONE;
}

function effectiveType(cell: BoardCell): PieceTypeValue {
  return cell.isHidden ? cell.slotType : cell.type;
}

function buildBoardGrid(pieces: readonly VisiblePiece[]): BoardGrid {
  const grid: BoardGrid = new Array<BoardCell | null>(BOARD_CELL_COUNT).fill(
    null,
  );
  for (const p of pieces) {
    if (!isValidPos(p.row, p.col) || p.side === Side.NONE) {
      continue;
    }
    const slotType = p.is_hidden
      ? getInitialSlotType(p.side, p.row, p.col)
      : p.type;
    grid[cellIndex(p.row, p.col)] = {
      side: p.side,
      type: p.type,
      isHidden: p.is_hidden,
      slotType,
    };
  }
  return grid;
}

function countBetweenOrthogonal(
  grid: BoardGrid,
  fromRow: number,
  fromCol: number,
  toRow: number,
  toCol: number,
): number {
  let count = 0;
  if (fromRow === toRow) {
    const step = toCol > fromCol ? 1 : -1;
    for (let c = fromCol + step; c !== toCol; c += step) {
      if (grid[cellIndex(fromRow, c)] !== null) {
        count += 1;
      }
    }
  } else if (fromCol === toCol) {
    const step = toRow > fromRow ? 1 : -1;
    for (let r = fromRow + step; r !== toRow; r += step) {
      if (grid[cellIndex(r, fromCol)] !== null) {
        count += 1;
      }
    }
  }
  return count;
}

function canPieceMove(
  grid: BoardGrid,
  fromRow: number,
  fromCol: number,
  toRow: number,
  toCol: number,
): boolean {
  const src = grid[cellIndex(fromRow, fromCol)];
  if (!src) {
    return false;
  }
  const dst = grid[cellIndex(toRow, toCol)];
  const dr = toRow - fromRow;
  const dc = toCol - fromCol;
  const adr = Math.abs(dr);
  const adc = Math.abs(dc);
  const type = effectiveType(src);

  switch (type) {
    case PieceType.GENERAL:
      return isInPalace(src.side, toRow, toCol) && adr + adc === 1;

    case PieceType.ADVISOR:
      if (adr !== 1 || adc !== 1) {
        return false;
      }
      // Hidden advisor stays inside palace; revealed advisor may leave palace & cross river.
      if (src.isHidden && !isInPalace(src.side, toRow, toCol)) {
        return false;
      }
      return true;

    case PieceType.ELEPHANT: {
      if (adr !== 2 || adc !== 2) {
        return false;
      }
      // Hidden elephant cannot cross river; revealed elephant may cross river.
      if (src.isHidden && hasCrossedRiver(src.side, toRow)) {
        return false;
      }
      const eyeRow = fromRow + dr / 2;
      const eyeCol = fromCol + dc / 2;
      return grid[cellIndex(eyeRow, eyeCol)] === null;
    }

    case PieceType.HORSE: {
      if (!((adr === 2 && adc === 1) || (adr === 1 && adc === 2))) {
        return false;
      }
      const legRow = adr === 2 ? fromRow + dr / 2 : fromRow;
      const legCol = adc === 2 ? fromCol + dc / 2 : fromCol;
      return grid[cellIndex(legRow, legCol)] === null;
    }

    case PieceType.CHARIOT:
      if (dr !== 0 && dc !== 0) {
        return false;
      }
      return countBetweenOrthogonal(grid, fromRow, fromCol, toRow, toCol) === 0;

    case PieceType.CANNON: {
      if (dr !== 0 && dc !== 0) {
        return false;
      }
      const between = countBetweenOrthogonal(
        grid,
        fromRow,
        fromCol,
        toRow,
        toCol,
      );
      return dst === null ? between === 0 : between === 1;
    }

    case PieceType.SOLDIER: {
      if (adr + adc !== 1) {
        return false;
      }
      const forwardDr = src.side === Side.RED ? -1 : 1;
      if (dr === -forwardDr) {
        return false;
      }
      if (!hasCrossedRiver(src.side, fromRow) && dc !== 0) {
        return false;
      }
      return true;
    }

    case PieceType.NONE:
    case PieceType.HIDDEN:
      return false;
  }
}

function findGeneral(grid: BoardGrid, side: SideValue): Position | null {
  for (let r = 0; r < BOARD_ROWS; r++) {
    for (let c = 0; c < BOARD_COLS; c++) {
      const cell = grid[cellIndex(r, c)];
      if (
        cell &&
        cell.side === side &&
        !cell.isHidden &&
        cell.type === PieceType.GENERAL
      ) {
        return { row: r, col: c };
      }
    }
  }
  return null;
}

function areGeneralsFacing(grid: BoardGrid): boolean {
  const redGen = findGeneral(grid, Side.RED);
  const blackGen = findGeneral(grid, Side.BLACK);
  if (!redGen || !blackGen) {
    return false;
  }
  if (redGen.col !== blackGen.col) {
    return false;
  }
  return (
    countBetweenOrthogonal(
      grid,
      redGen.row,
      redGen.col,
      blackGen.row,
      blackGen.col,
    ) === 0
  );
}

function isGeneralUnderAttack(grid: BoardGrid, defender: SideValue): boolean {
  const genPos = findGeneral(grid, defender);
  if (!genPos) {
    return false;
  }
  const attacker = opponentOf(defender);
  for (let r = 0; r < BOARD_ROWS; r++) {
    for (let c = 0; c < BOARD_COLS; c++) {
      const cell = grid[cellIndex(r, c)];
      if (!cell || cell.side !== attacker) {
        continue;
      }
      if (canPieceMove(grid, r, c, genPos.row, genPos.col)) {
        return true;
      }
    }
  }
  return false;
}

function leavesOwnGeneralInCheck(
  grid: BoardGrid,
  actorSide: SideValue,
  fromRow: number,
  fromCol: number,
  toRow: number,
  toCol: number,
): boolean {
  const src = grid[cellIndex(fromRow, fromCol)];
  if (!src) {
    return true;
  }
  const sim = grid.slice();
  sim[cellIndex(toRow, toCol)] = src.isHidden
    ? { ...src, isHidden: false }
    : src;
  sim[cellIndex(fromRow, fromCol)] = null;

  if (areGeneralsFacing(sim)) {
    return true;
  }
  return isGeneralUnderAttack(sim, actorSide);
}

function validateMoveOnGrid(
  grid: BoardGrid,
  actorSide: SideValue,
  fromRow: number,
  fromCol: number,
  toRow: number,
  toCol: number,
): boolean {
  if (!isValidPos(fromRow, fromCol) || !isValidPos(toRow, toCol)) {
    return false;
  }
  if (fromRow === toRow && fromCol === toCol) {
    return false;
  }
  const src = grid[cellIndex(fromRow, fromCol)];
  if (!src || src.side !== actorSide) {
    return false;
  }
  const dst = grid[cellIndex(toRow, toCol)];
  if (dst && dst.side === actorSide) {
    return false;
  }
  if (!canPieceMove(grid, fromRow, fromCol, toRow, toCol)) {
    return false;
  }
  return !leavesOwnGeneralInCheck(
    grid,
    actorSide,
    fromRow,
    fromCol,
    toRow,
    toCol,
  );
}

/**
 * Generates all legal destination coordinates for the piece at {@link from}
 * under exact Jieqi rules matching `server-cpp/engine/src/jieqi_logic.cc`
 * (including hidden initial-slot rules, revealed advisor/elephant mobility,
 * flying-general prohibition, and self-check filtering).
 */
export function getJieqiLegalTargets(
  pieces: readonly VisiblePiece[],
  from: Position,
  actorSide: SideValue,
): Position[] {
  if (!isValidPos(from.row, from.col) || actorSide === Side.NONE) {
    return [];
  }
  const grid = buildBoardGrid(pieces);
  const src = grid[cellIndex(from.row, from.col)];
  if (!src || src.side !== actorSide) {
    return [];
  }

  const targets: Position[] = [];
  const tryAdd = (toRow: number, toCol: number): void => {
    if (validateMoveOnGrid(grid, actorSide, from.row, from.col, toRow, toCol)) {
      targets.push({ row: toRow, col: toCol });
    }
  };

  const type = effectiveType(src);
  switch (type) {
    case PieceType.GENERAL:
    case PieceType.SOLDIER:
      for (const [dr, dc] of ORTHOGONAL_DIRS) {
        tryAdd(from.row + dr, from.col + dc);
      }
      break;

    case PieceType.ADVISOR:
      for (const [dr, dc] of DIAGONAL_STEP1_DIRS) {
        tryAdd(from.row + dr, from.col + dc);
      }
      break;

    case PieceType.ELEPHANT:
      for (const [dr, dc] of DIAGONAL_STEP2_DIRS) {
        tryAdd(from.row + dr, from.col + dc);
      }
      break;

    case PieceType.HORSE:
      for (const [dr, dc] of HORSE_DIRS) {
        tryAdd(from.row + dr, from.col + dc);
      }
      break;

    case PieceType.CHARIOT:
    case PieceType.CANNON:
      for (let nr = 0; nr < BOARD_ROWS; nr++) {
        if (nr !== from.row) {
          tryAdd(nr, from.col);
        }
      }
      for (let nc = 0; nc < BOARD_COLS; nc++) {
        if (nc !== from.col) {
          tryAdd(from.row, nc);
        }
      }
      break;

    case PieceType.NONE:
    case PieceType.HIDDEN:
      break;
  }

  return targets;
}

/** Returns true if {@link pos} is present in {@link targets}. */
export function isPositionInTargets(
  targets: readonly Position[],
  pos: Position,
): boolean {
  return targets.some((t) => t.row === pos.row && t.col === pos.col);
}
