------------------------------ MODULE MCRetry ------------------------------
(* A tree with a retry policy: root -> p, b; p (policy) -> t (its attempt); *)
(* t -> c.                                                                  *)
EXTENDS Slots

MCNodes == {"root", "p", "t", "c", "b"}
MCParent == [n \in MCNodes |->
               CASE n = "root" -> None
                 [] n \in {"p", "b"} -> "root"
                 [] n = "t" -> "p"
                 [] OTHER -> "t"]
MCKids == [n \in MCNodes |->
             CASE n = "root" -> <<"p", "b">>
               [] n = "p" -> <<"t">>
               [] n = "t" -> <<"c">>
               [] OTHER -> <<>>]
MCPolicy == {"p"}
MCAttempt == {"t"}
=============================================================================
