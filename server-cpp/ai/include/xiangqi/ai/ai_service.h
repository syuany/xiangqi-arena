#ifndef XIANGQI_AI_AI_SERVICE_H_
#define XIANGQI_AI_AI_SERVICE_H_

#include "xiangqi/ai/search_engine.h"

#ifdef XIANGQI_HAS_GRPC

#include <grpcpp/grpcpp.h>

#include "internal/ai_service.grpc.pb.h"

namespace xiangqi::ai {

// Internal gRPC ChessAIService implementation (enabled on Linux after running
// `make proto` with XIANGQI_HAS_GRPC defined).
class ChessAIServiceImpl final
    : public xiangqi::internal::ChessAIService::Service {
 public:
  // `engine` must be non-null and outlive this service.
  explicit ChessAIServiceImpl(SearchEngine* engine);
  ~ChessAIServiceImpl() override = default;

  grpc::Status ComputeBestMove(
      grpc::ServerContext* context,
      const xiangqi::internal::ComputeBestMoveReq* request,
      xiangqi::internal::ComputeBestMoveResp* response) override;

  grpc::Status EvaluateReplay(
      grpc::ServerContext* context,
      const xiangqi::internal::EvaluateReplayReq* request,
      xiangqi::internal::EvaluateReplayResp* response) override;

 private:
  SearchEngine* engine_;  // Non-owning.
};

}  // namespace xiangqi::ai

#endif  // XIANGQI_HAS_GRPC

#endif  // XIANGQI_AI_AI_SERVICE_H_
