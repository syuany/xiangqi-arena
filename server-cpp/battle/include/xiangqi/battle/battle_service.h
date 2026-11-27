#ifndef XIANGQI_BATTLE_BATTLE_SERVICE_H_
#define XIANGQI_BATTLE_BATTLE_SERVICE_H_

#include "xiangqi/battle/room_manager.h"

#ifdef XIANGQI_HAS_GRPC

#include <grpcpp/grpcpp.h>

#include <condition_variable>
#include <deque>
#include <mutex>

#include "internal/battle_service.grpc.pb.h"

namespace xiangqi {

// Internal gRPC BattleService implementation (enabled on Linux after running
// `make proto` with XIANGQI_HAS_GRPC defined).
class BattleServiceImpl final
    : public xiangqi::internal::BattleService::Service {
 public:
  // `room_manager` must be non-null and outlive this service.
  explicit BattleServiceImpl(RoomManager* room_manager);
  ~BattleServiceImpl() override = default;

  // Enqueues asynchronous room events (e.g., timeout game-overs) for streaming.
  void EnqueueRoomEvent(const RoomEvent& event);

  grpc::Status CreateRoom(grpc::ServerContext* context,
                          const xiangqi::internal::CreateRoomReq* request,
                          xiangqi::internal::CreateRoomResp* response) override;

  grpc::Status JoinRoom(grpc::ServerContext* context,
                        const xiangqi::internal::JoinRoomReq* request,
                        xiangqi::internal::JoinRoomResp* response) override;

  grpc::Status GetSnapshot(
      grpc::ServerContext* context,
      const xiangqi::internal::GetSnapshotReq* request,
      xiangqi::internal::GetSnapshotResp* response) override;

  grpc::Status SubmitMove(grpc::ServerContext* context,
                          const xiangqi::internal::SubmitMoveReq* request,
                          xiangqi::internal::SubmitMoveResp* response) override;

  grpc::Status UndoMove(grpc::ServerContext* context,
                        const xiangqi::internal::UndoMoveReq* request,
                        xiangqi::internal::UndoMoveResp* response) override;

  grpc::Status Resign(grpc::ServerContext* context,
                      const xiangqi::internal::InternalResignReq* request,
                      xiangqi::internal::InternalResignResp* response) override;

  grpc::Status UpdatePresence(
      grpc::ServerContext* context,
      const xiangqi::internal::UpdatePresenceReq* request,
      xiangqi::internal::UpdatePresenceResp* response) override;

  grpc::Status StreamRoomEvents(
      grpc::ServerContext* context,
      const xiangqi::internal::StreamRoomEventsReq* request,
      grpc::ServerWriter<xiangqi::internal::RoomEvent>* writer) override;

 private:
  RoomManager* room_manager_;  // Non-owning.
  std::mutex event_mu_;
  std::condition_variable event_cv_;
  std::deque<RoomEvent> pending_events_;
};

}  // namespace xiangqi

#endif  // XIANGQI_HAS_GRPC

#endif  // XIANGQI_BATTLE_BATTLE_SERVICE_H_
