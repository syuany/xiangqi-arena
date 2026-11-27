#pragma once

#include "xiangqi/battle/room_manager.hpp"

#ifdef XIANGQI_HAS_GRPC

#include <condition_variable>
#include <deque>
#include <mutex>

#include <grpcpp/grpcpp.h>

#include "internal/battle_service.grpc.pb.h"

namespace xiangqi {

// gRPC 内部战斗服实现（Linux 执行 `make proto` 后由 XIANGQI_HAS_GRPC 自动启用）
class BattleServiceImpl final : public xiangqi::internal::BattleService::Service {
 public:
  explicit BattleServiceImpl(RoomManager& room_manager);
  ~BattleServiceImpl() override = default;

  // 由 RoomManager 事件回调推送异步房间事件（如读秒超时、断线超时判负）
  void EnqueueRoomEvent(const RoomEvent& event);

  grpc::Status CreateRoom(grpc::ServerContext* context,
                          const xiangqi::internal::CreateRoomReq* request,
                          xiangqi::internal::CreateRoomResp* response) override;

  grpc::Status GetSnapshot(grpc::ServerContext* context,
                           const xiangqi::internal::GetSnapshotReq* request,
                           xiangqi::internal::GetSnapshotResp* response) override;

  grpc::Status SubmitMove(grpc::ServerContext* context,
                          const xiangqi::internal::SubmitMoveReq* request,
                          xiangqi::internal::SubmitMoveResp* response) override;

  grpc::Status Resign(grpc::ServerContext* context,
                      const xiangqi::internal::InternalResignReq* request,
                      xiangqi::internal::InternalResignResp* response) override;

  grpc::Status UpdatePresence(grpc::ServerContext* context,
                              const xiangqi::internal::UpdatePresenceReq* request,
                              xiangqi::internal::UpdatePresenceResp* response) override;

  grpc::Status StreamRoomEvents(
      grpc::ServerContext* context,
      const xiangqi::internal::StreamRoomEventsReq* request,
      grpc::ServerWriter<xiangqi::internal::RoomEvent>* writer) override;

 private:
  RoomManager& room_manager_;
  std::mutex event_mu_;
  std::condition_variable event_cv_;
  std::deque<RoomEvent> pending_events_;
};

} // namespace xiangqi

#endif // XIANGQI_HAS_GRPC
