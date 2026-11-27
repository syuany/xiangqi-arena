package match

import (
	"fmt"
	"math"
)

const (
	// DefaultELO 是新玩家的默认初始 ELO 积分。
	DefaultELO int32 = 1200

	// MinELO 是玩家 ELO 积分下限，避免连败后出现负数。
	MinELO int32 = 100

	// DefaultKFactor 是标准 ELO 算法使用的 K 因子。
	DefaultKFactor float64 = 32

	// OutcomeWin 表示对局获胜的得分值。
	OutcomeWin float64 = 1.0

	// OutcomeDraw 表示对局和棋的得分值。
	OutcomeDraw float64 = 0.5

	// OutcomeLoss 表示对局告负的得分值。
	OutcomeLoss float64 = 0.0

	eloScaleDivisor float64 = 400.0
	rankBaseELO     int32   = 800
	rankStepELO     int32   = 50
	rankMajorCount  int     = 9
	rankMinorCount  int     = 3
)

// ExpectedScore 计算选手 A 面对选手 B 时的 ELO 期望胜率（范围 0~1）。
func ExpectedScore(ratingA, ratingB int32) float64 {
	exponent := float64(ratingB-ratingA) / eloScaleDivisor
	return 1.0 / (1.0 + math.Pow(10.0, exponent))
}

// CalculateDelta 根据标准 ELO 算法（K=32）计算双方积分变化量。
// scoreA 取值应为 OutcomeWin (1.0)、OutcomeDraw (0.5) 或 OutcomeLoss (0.0)。
func CalculateDelta(ratingA, ratingB int32, scoreA float64) (deltaA, deltaB int32) {
	expA := ExpectedScore(ratingA, ratingB)
	deltaA = int32(math.Round(DefaultKFactor * (scoreA - expA)))
	deltaB = -deltaA
	return deltaA, deltaB
}

// ApplyOutcome 计算双方结算后的新 ELO 与实际增减量（保证不低于 MinELO）。
func ApplyOutcome(redELO, blackELO int32, scoreRed float64) (newRed, newBlack, deltaRed, deltaBlack int32) {
	rawRed, rawBlack := CalculateDelta(redELO, blackELO, scoreRed)
	newRed = clampELO(redELO + rawRed)
	newBlack = clampELO(blackELO + rawBlack)
	return newRed, newBlack, newRed - redELO, newBlack - blackELO
}

// RankTitle 将 ELO 积分映射为业余段位称号（业余 1-1 ~ 业余 9-3）。
func RankTitle(elo int32) string {
	maxTier := rankMajorCount*rankMinorCount - 1
	tier := 0
	if elo > rankBaseELO {
		tier = int((elo - rankBaseELO) / rankStepELO)
	}
	if tier > maxTier {
		tier = maxTier
	}
	major := tier/rankMinorCount + 1
	minor := tier%rankMinorCount + 1
	return fmt.Sprintf("业余 %d-%d", major, minor)
}

func clampELO(elo int32) int32 {
	if elo < MinELO {
		return MinELO
	}
	return elo
}
